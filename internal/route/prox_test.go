package route

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
)

// H10's done-when, through the real adapters: an internal Claude request
// goes to prox over the Messages API; when prox's accounts are spent (429
// with Retry-After) it falls through to openrouter, and prox serves again
// once Retry-After has passed.
func TestInternalClaudeGoesToProxAndFallsThrough(t *testing.T) {
	prox := &fakeProx{}
	proxSrv := httptest.NewServer(prox)
	defer proxSrv.Close()
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"c1","object":"chat.completion","created":1,"model":"anthropic/claude-sonnet-5.5",
			"choices":[{"index":0,"message":{"role":"assistant","content":"from openrouter"},"finish_reason":"stop"}],
			"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer openrouter.Close()

	clk := &clock{t: time.Unix(1000, 0)}
	r := New(Deps{Snapshots: proxConfig(t, proxSrv.URL, openrouter.URL+"/v1"), Models: adapter.New(adapter.EnvCredentials(func(string) string { return "k" })), Now: clk.now})
	call := Call{Caller: "internal", Tenant: "internal:me", PolicyName: "internal", Model: "anthropic/claude-sonnet-5-5", Options: hello()}

	served := func() string {
		t.Helper()
		s, _, err := r.Generate(context.Background(), call)
		if err != nil {
			t.Fatal(err)
		}
		return s.Endpoint.Upstream
	}
	if got := served(); got != "prox" || prox.model.Load() != "claude-sonnet-5-5" {
		t.Fatalf("served by %s asking prox for %v, want prox with its own id", got, prox.model.Load())
	}
	prox.spent.Store(true)
	if got := served(); got != "openrouter" {
		t.Fatalf("with prox spent, served by %s", got)
	}
	prox.spent.Store(false)
	clk.advance(29 * time.Second)
	if got := served(); got != "openrouter" || prox.calls.Load() != 2 {
		t.Fatalf("prox cools down for its Retry-After: served by %s, prox called %d times", got, prox.calls.Load())
	}
	clk.advance(time.Second)
	if got := served(); got != "prox" {
		t.Fatalf("after Retry-After prox serves again, got %s", got)
	}
}

// fakeProx answers the Messages API, or 429 while its accounts are spent.
type fakeProx struct {
	spent atomic.Bool
	calls atomic.Int32
	model atomic.Value
}

func (f *fakeProx) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	if r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	if f.spent.Load() {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"all accounts spent"}}`)
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	decodeJSON(r, &req)
	f.model.Store(req.Model)
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-5-5",
		"content":[{"type":"text","text":"from prox"}],"stop_reason":"end_turn",
		"usage":{"input_tokens":1,"output_tokens":1}}`)
}

// proxConfig is the providers.md setup: prox (free, explicit models) ahead
// of openrouter for internal Claude traffic.
func proxConfig(t *testing.T, proxURL, openrouterURL string) *snapshot.Holder {
	t.Helper()
	raw := catalog.Raw{"openrouter": {Models: map[string]catalog.RawModel{
		"anthropic/claude-sonnet-5.5": {Name: "Claude Sonnet 5.5", Canonical: "anthropic/claude-sonnet-5-5", Cost: &catalog.RawCost{Input: 3, Output: 15}},
	}}}
	ups := []upstream.Upstream{
		{ID: "prox", Adapter: "anthropic", BaseURL: proxURL, Credential: "env:PROX_CLIENT_KEY", Free: true, Enabled: true},
		{ID: "openrouter", Adapter: "openaicompat", BaseURL: openrouterURL, Credential: "env:OPENROUTER_API_KEY", CatalogKey: "openrouter", Enabled: true},
	}
	internal, err := policy.Parse([]byte(`{"name":"internal","models":["*"],"rules":[
		{"name":"claude","match":{"model":"anthropic/*","tenant":"internal:*"},"strategy":"priority","endpoints":["prox","openrouter"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	h, err := snapshot.New(raw, snapshot.Config{
		Upstreams: ups,
		Models:    map[string][]catalog.Explicit{"prox": {{Model: "anthropic/claude-sonnet-5-5", UpstreamModel: "claude-sonnet-5-5"}}},
		Policies:  []*policy.Policy{internal},
		Ceilings:  map[caller.ID]caller.Ceiling{"internal": everyone["internal"]},
	}, snapshot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func decodeJSON(r *http.Request, v any) {
	json.UnmarshalRead(r.Body, v)
}
