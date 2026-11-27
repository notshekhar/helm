package reload

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
)

// source serves one policy whose models an edit can change.
type source struct {
	mu     sync.Mutex
	models string
}

func (s *source) set(models string) { s.mu.Lock(); s.models = models; s.mu.Unlock() }

func (s *source) ListUpstreams(context.Context) ([]upstream.Upstream, error) {
	return []upstream.Upstream{{ID: "acme", CatalogKey: "acme", Enabled: true}}, nil
}
func (s *source) NamedPolicies(context.Context) ([]*policy.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := policy.Parse([]byte(`{"name":"p","models":["` + s.models + `"]}`))
	return []*policy.Policy{p}, err
}
func (s *source) Ceilings(context.Context) (map[caller.ID]caller.Ceiling, error) { return nil, nil }
func (s *source) CallerSecrets(context.Context) ([]caller.Secret, error)         { return nil, nil }
func (s *source) CatalogOverrides(context.Context) (catalog.Overrides, error)    { return nil, nil }
func (s *source) UpstreamModels(context.Context) (map[string][]catalog.Explicit, error) {
	return nil, nil
}

var raw = catalog.Raw{"acme": {Models: map[string]catalog.RawModel{
	"acme/a": {Name: "A", Canonical: "acme/a", Cost: &catalog.RawCost{Input: 1, Output: 1}},
	"acme/b": {Name: "B", Canonical: "acme/b", Cost: &catalog.RawCost{Input: 1, Output: 1}},
}}}

func serving(h *snapshot.Holder) string { return h.Current().Policies["p"].Models[0] }

// The listener drops after one notification; a change made while it's
// down still lands, because reconnecting reloads.
func TestRunReloadsAcrossReconnects(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	src := &source{models: "acme/a"}
	cfg, err := Load(ctx, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := snapshot.New(raw, cfg, snapshot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r := &Reloader{Holder: holder, Source: src, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	connects := 0
	listen := func(ctx context.Context, ready, changed func()) error {
		connects++
		ready()
		if connects == 1 {
			src.set("acme/b") // changed while the connection is about to drop
			return errors.New("connection reset")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	go r.Run(ctx, listen)
	for serving(holder) != "acme/b" {
		if ctx.Err() != nil {
			t.Fatalf("still serving %s after the reconnect", serving(holder))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestReloadKeepsServingOnARefusedConfig(t *testing.T) {
	src := &source{models: "acme/a"}
	cfg, _ := Load(context.Background(), src, nil)
	holder, _ := snapshot.New(raw, cfg, snapshot.Options{})
	r := &Reloader{Holder: holder, Source: src, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	src.set("nobody/*")
	if err := r.Reload(context.Background()); err == nil {
		t.Fatal("a policy matching nothing must be refused")
	}
	if serving(holder) != "acme/a" || holder.LastError() == nil {
		t.Fatalf("serving %s, last error %v", serving(holder), holder.LastError())
	}
}
