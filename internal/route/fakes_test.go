package route

import (
	"context"
	"regexp"
	"sync"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
)

// script is how one fake upstream behaves.
type script struct {
	err   error                 // the call fails with this
	parts []provider.StreamPart // else it streams these…
	hang  bool                  // …then stays open until cancelled
}

// fakeModels plays a script per upstream and counts calls.
type fakeModels struct {
	mu      sync.Mutex
	scripts map[string]script
	calls   map[string]int
	got     map[string]provider.CallOptions
	ended   chan string // upstream id, when a hanging call is cancelled
}

func newFakes(scripts map[string]script) *fakeModels {
	return &fakeModels{scripts: scripts, calls: map[string]int{}, got: map[string]provider.CallOptions{}, ended: make(chan string, 8)}
}

func (f *fakeModels) set(up string, s script) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts[up] = s
}

func (f *fakeModels) count(up string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[up]
}

func (f *fakeModels) LanguageModel(up upstream.Upstream, id string) (provider.LanguageModel, error) {
	return &fakeModel{f: f, up: up.ID, id: id}, nil
}

type fakeModel struct {
	f      *fakeModels
	up, id string
}

func (m *fakeModel) SpecificationVersion() string { return provider.SpecificationVersion }
func (m *fakeModel) Provider() string             { return m.up }
func (m *fakeModel) ModelID() string              { return m.id }
func (m *fakeModel) SupportedURLs(context.Context) (map[string][]*regexp.Regexp, error) {
	return nil, nil
}

func (m *fakeModel) start(opts provider.CallOptions) script {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	m.f.calls[m.up]++
	m.f.got[m.up] = opts
	return m.f.scripts[m.up]
}

func (m *fakeModel) DoGenerate(_ context.Context, opts provider.CallOptions) (*provider.GenerateResult, error) {
	s := m.start(opts)
	if s.err != nil {
		return nil, s.err
	}
	return &provider.GenerateResult{Content: []provider.Content{provider.Text{Text: "from " + m.up}}}, nil
}

func (m *fakeModel) DoStream(ctx context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	s := m.start(opts)
	if s.err != nil {
		return nil, s.err
	}
	out := make(chan provider.StreamPart)
	go func() {
		defer close(out)
		for _, p := range s.parts {
			select {
			case out <- p:
			case <-ctx.Done():
				return
			}
		}
		if s.hang {
			<-ctx.Done()
			m.f.ended <- m.up
		}
	}()
	return &provider.StreamResult{Stream: out}, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// threeUpstreams serves acme/chat-1 on a, b and c, in that order, and
// acme/notools (no tool support) on a.
func threeUpstreams(tweaks ...func(*upstream.Upstream)) *snapshot.Holder {
	tools := true
	chat := catalog.RawModel{Name: "Chat", Canonical: "acme/chat-1", ToolCall: &tools, Cost: &catalog.RawCost{Input: 1, Output: 2}}
	raw := catalog.Raw{}
	var ups []upstream.Upstream
	for _, id := range []string{"a", "b", "c"} {
		raw[id] = catalog.RawProvider{Models: map[string]catalog.RawModel{"acme/chat-1": chat}}
		up := upstream.Upstream{ID: id, CatalogKey: id, Enabled: true}
		for _, tweak := range tweaks {
			tweak(&up)
		}
		ups = append(ups, up)
	}
	noTools := false
	raw["a"].Models["acme/notools"] = catalog.RawModel{Name: "No tools", Canonical: "acme/notools", ToolCall: &noTools, Cost: &catalog.RawCost{Input: 1, Output: 2}}
	return holderWith(raw, ups, everyone)
}

// holderWith is a snapshot over raw and ups carrying the seeded named
// policies and these ceilings.
func holderWith(raw catalog.Raw, ups []upstream.Upstream, ceilings map[caller.ID]caller.Ceiling) *snapshot.Holder {
	seeded, err := policy.Seeded()
	if err != nil {
		panic(err)
	}
	h, err := snapshot.New(raw, snapshot.Config{Upstreams: ups, Policies: seeded, Ceilings: ceilings}, snapshot.Options{})
	if err != nil {
		panic(err)
	}
	return h
}

var everyone = map[caller.ID]caller.Ceiling{
	"internal": {Upstreams: []string{"*"}, Models: []string{"*"}, Tenants: []string{"internal:*"}, InlinePolicies: true},
	"oboe":     {Upstreams: []string{"a", "b"}, Models: []string{"*"}, Tenants: []string{"oboe:*"}, InlinePolicies: true},
	"market":   {Upstreams: []string{"a"}, Models: []string{"*"}, Tenants: []string{"market:*"}},
}

func newTestRouter(fakes *fakeModels) (*Router, *clock) {
	clk := &clock{t: time.Unix(1000, 0)}
	return New(Deps{Snapshots: threeUpstreams(), Models: fakes, Now: clk.now}), clk
}

func hello() provider.CallOptions {
	return provider.CallOptions{Prompt: provider.Prompt{provider.UserMessage{Content: []provider.UserPart{provider.TextPart{Text: "hi"}}}}}
}

// chatCall is internal asking for acme/chat-1 under the default policy.
func chatCall() Call {
	return Call{Caller: "internal", Tenant: "internal:me", PolicyName: "default", Model: "acme/chat-1", Options: hello()}
}

var textParts = []provider.StreamPart{
	provider.StreamStart{},
	provider.TextStart{ID: "t"},
	provider.TextDelta{ID: "t", Delta: "hi"},
	provider.TextEnd{ID: "t"},
	provider.Finish{FinishReason: provider.FinishReason{Unified: provider.FinishStop}},
}

func drain(parts <-chan provider.StreamPart) []provider.StreamPart {
	var out []provider.StreamPart
	for p := range parts {
		out = append(out, p)
	}
	return out
}
