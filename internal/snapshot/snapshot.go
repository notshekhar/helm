// Package snapshot holds the config every request reads — catalog,
// upstreams, named policies, caller ceilings and secrets — built together
// into one immutable value. A request reads the current snapshot once and
// uses it throughout, so a rebuild mid-request can never mix two configs.
package snapshot

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/upstream"
)

// Config is the part operators edit; the catalog comes from models.dev
// plus each upstream's explicit Models, patched by Overrides.
type Config struct {
	Upstreams []upstream.Upstream
	Models    map[string][]catalog.Explicit // by upstream id
	Overrides catalog.Overrides
	Policies  []*policy.Policy
	Ceilings  map[caller.ID]caller.Ceiling
	Callers   *caller.Registry
}

// Snapshot is one consistent view of helm's config. Never modified.
type Snapshot struct {
	Version     int64 // increases on every swap
	Catalog     *catalog.Catalog
	Upstreams   map[string]upstream.Upstream
	Policies    map[string]*policy.Policy // named policies
	Ceilings    map[caller.ID]caller.Ceiling
	Callers     *caller.Registry
	NotReady    map[string]string // enabled upstreams that can't be called, and why
	BuiltAt     time.Time
	upstreamIDs map[string]bool
}

// UpstreamIDs is the set policies are validated against.
func (s *Snapshot) UpstreamIDs() map[string]bool { return s.upstreamIDs }

// Options are the holder's seams.
type Options struct {
	Now func() time.Time
	// Ready says why an enabled upstream can't be called (in production,
	// most often a key that isn't set), or nil. One that isn't ready
	// serves nothing and is listed in Snapshot.NotReady. Optional.
	Ready func(upstream.Upstream) error
}

// Holder keeps the current snapshot and builds the next one. Only a build
// that passes every check swaps in; a failed one leaves the current
// snapshot serving and is kept as LastError for the dashboard.
type Holder struct {
	mu      sync.Mutex // one rebuild at a time; guards everything below current
	current atomic.Pointer[Snapshot]
	raw     catalog.Raw
	cfg     Config
	opts    Options
	lastErr error
}

// New builds the first snapshot; boot refuses a config that fails a check.
func New(raw catalog.Raw, cfg Config, opts Options) (*Holder, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	h := &Holder{opts: opts}
	if _, err := h.swap(raw, cfg, nil); err != nil {
		return nil, err
	}
	return h, nil
}

// Current is the snapshot to use for one request.
func (h *Holder) Current() *Snapshot { return h.current.Load() }

// Identify finds the caller a secret belongs to, in the current snapshot.
func (h *Holder) Identify(secret string) (caller.ID, bool) {
	return h.Current().Callers.Identify(secret)
}

// LastError is why the most recent rebuild was refused; nil once a later
// rebuild succeeds.
func (h *Holder) LastError() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr
}

// Replace rebuilds with an operator's edited config.
func (h *Holder) Replace(cfg Config) (*Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.swap(h.raw, cfg, nil)
}

// ReplaceCatalog rebuilds with fresh models.dev data. A catalog that would
// lose too many endpoints is refused and the current one keeps serving.
func (h *Holder) ReplaceCatalog(raw catalog.Raw) (*Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cur := h.current.Load()
	return h.swap(raw, h.cfg, func(next *Snapshot) error {
		return catalog.CheckReplacement(cur.Catalog, next.Catalog)
	})
}

// Check reports whether cfg would build, without swapping it in: an admin
// edit is checked inside its transaction and refused before it commits.
func (h *Holder) Check(cfg Config) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.checked(h.raw, cfg, nil)
	return err
}

// swap stores the next snapshot if it passes every check. Called with mu
// held (or before the holder is shared).
func (h *Holder) swap(raw catalog.Raw, cfg Config, extra func(*Snapshot) error) (*Snapshot, error) {
	next, err := h.checked(raw, cfg, extra)
	if h.lastErr = err; err != nil {
		return h.current.Load(), err
	}
	h.raw, h.cfg = raw, cfg
	h.current.Store(next)
	return next, nil
}

func (h *Holder) checked(raw catalog.Raw, cfg Config, extra func(*Snapshot) error) (*Snapshot, error) {
	next, err := h.build(raw, cfg)
	if err == nil && extra != nil {
		err = extra(next)
	}
	return next, err
}

func (h *Holder) build(raw catalog.Raw, cfg Config) (*Snapshot, error) {
	version := int64(1)
	if cur := h.current.Load(); cur != nil {
		version = cur.Version + 1
	}
	notReady := h.notReady(cfg.Upstreams)
	s := &Snapshot{
		Version:   version,
		Catalog:   catalog.Build(raw, sources(cfg.Upstreams, cfg.Models, notReady), cfg.Overrides),
		NotReady:  notReady,
		Upstreams: make(map[string]upstream.Upstream, len(cfg.Upstreams)),
		Ceilings:  cfg.Ceilings,
		Callers:   cfg.Callers,
		BuiltAt:   h.opts.Now(),
	}
	s.upstreamIDs = make(map[string]bool, len(cfg.Upstreams))
	for _, u := range cfg.Upstreams {
		s.Upstreams[u.ID] = u
		s.upstreamIDs[u.ID] = true
	}
	if s.Callers == nil {
		s.Callers, _ = caller.NewRegistry(nil)
	}
	policies, err := namedPolicies(cfg.Policies, s)
	s.Policies = policies
	return s, errors.Join(err, caller.CheckCeilings(s.Callers, s.Ceilings), cfg.Overrides.Check(), catalog.CheckExplicit(cfg.Models))
}

// notReady is why each enabled upstream can't be called, by id.
func (h *Holder) notReady(ups []upstream.Upstream) map[string]string {
	out := map[string]string{}
	if h.opts.Ready == nil {
		return out
	}
	for _, u := range ups {
		if !u.Enabled {
			continue
		}
		if err := h.opts.Ready(u); err != nil {
			out[u.ID] = err.Error()
		}
	}
	return out
}

// sources are the enabled, callable upstreams. The rest contribute no
// endpoints, so nothing routes to them.
func sources(ups []upstream.Upstream, explicit map[string][]catalog.Explicit, notReady map[string]string) []catalog.Source {
	var out []catalog.Source
	for _, u := range ups {
		if _, broken := notReady[u.ID]; u.Enabled && !broken {
			out = append(out, catalog.Source{Upstream: u.ID, CatalogKey: u.CatalogKey, Models: explicit[u.ID], Free: u.Free})
		}
	}
	return out
}
