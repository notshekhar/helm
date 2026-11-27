package server

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/cost"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
	"github.com/notshekhar/helm/internal/wire"
)

// These tests run the whole H3 path for real — handler, router, adapter,
// pigo's openaicompat provider — against a fake OpenAI-style upstream.

// chunk is one chat.completion.chunk line.
func chunk(choice string) string {
	return `data: {"id":"r1","object":"chat.completion.chunk","created":1,"model":"vendor/m","choices":[` + choice + `]}` + "\n\n"
}

var (
	textReply = []string{
		chunk(`{"index":0,"delta":{"role":"assistant","content":"Hel"}}`),
		chunk(`{"index":0,"delta":{"content":"lo"}}`),
		chunk(`{"index":0,"delta":{},"finish_reason":"stop"}`),
		`data: {"id":"r1","object":"chat.completion.chunk","created":1,"model":"vendor/m","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":500,"prompt_tokens_details":{"cached_tokens":800}}}` + "\n\n",
		"data: [DONE]\n\n",
	}
	toolReply = []string{
		chunk(`{"index":0,"delta":{"role":"assistant","reasoning":"need to search"}}`),
		chunk(`{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"search","arguments":"{\"q\":"}}]}}`),
		chunk(`{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"cats\"}"}}]}}`),
		chunk(`{"index":0,"delta":{},"finish_reason":"tool_calls"}`),
		"data: [DONE]\n\n",
	}
)

// fakeUpstream answers every chat call with reply, or with status and body
// when status isn't 200. gotBody receives each request body.
type fakeUpstream struct {
	reply   []string
	status  int
	gotBody chan []byte
	gone    chan struct{} // closed when a streaming request's context ends
}

func (f *fakeUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if f.gotBody != nil {
		f.gotBody <- body
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		fmt.Fprint(w, `{"error":{"message":"upstream says no"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, line := range f.reply {
		fmt.Fprint(w, line)
		w.(http.Flusher).Flush()
	}
	if f.gone != nil {
		<-r.Context().Done()
		close(f.gone)
	}
}

// sonnet costs $3 in, $15 out, $0.30 cache read per MTok.
var sonnetCost = &catalog.RawCost{Input: 3, Output: 15, CacheRead: ptrF(0.3)}

func ptrF(f float64) *float64 { return &f }

// newModelServer wires a real router to an upstream "gw" at upstreamURL
// serving vendor/m, and returns the API handler plus a caller secret.
func newModelServer(t *testing.T, upstreamURL string) (http.Handler, string) {
	t.Helper()
	s, secret := modelServer(t, upstreamURL)
	return s.APIHandler(), secret
}

func modelServer(t *testing.T, upstreamURL string) (*Server, string) {
	t.Helper()
	raw := catalog.Raw{"gw": {Models: map[string]catalog.RawModel{
		"vendor/m": {Name: "M", Canonical: "vendor/m", Cost: sonnetCost},
	}}}
	ups := []upstream.Upstream{{ID: "gw", Adapter: "openaicompat", BaseURL: upstreamURL, Credential: "env:GW_KEY", CatalogKey: "gw", Enabled: true}}
	seeded, err := policy.Seeded()
	if err != nil {
		t.Fatal(err)
	}
	callers, secret := oboeOnly(t)
	holder, err := snapshot.New(raw, snapshot.Config{
		Upstreams: ups, Policies: seeded, Callers: callers,
		Ceilings: map[caller.ID]caller.Ceiling{"oboe": {Upstreams: []string{"gw"}, Models: []string{"*"}, Tenants: []string{"oboe:*"}, InlinePolicies: true}},
	}, snapshot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	router := route.New(route.Deps{
		Snapshots: holder,
		Models:    adapter.New(adapter.EnvCredentials(func(string) string { return "k" })),
	})
	return New(Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Callers: holder, DB: fakeDB{}, Router: router}), secret
}

func startFake(t *testing.T, f *fakeUpstream) string {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return srv.URL
}

func post(h http.Handler, secret, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	setCallHeaders(req, secret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// setCallHeaders makes req oboe's, under the seeded default policy.
func setCallHeaders(req *http.Request, secret string) {
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("x-helm-tenant", "oboe:user:1")
	req.Header.Set("x-helm-policy", "default")
}

const hiRequest = `{"v":1,"model":"vendor/m","prompt":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`

type event struct {
	name string
	data string
}

func readEvents(t *testing.T, body io.Reader) []event {
	t.Helper()
	var events []event
	var name string
	sc := bufio.NewScanner(body)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			events = append(events, event{name, strings.TrimPrefix(line, "data: ")})
		}
	}
	return events
}

func summaryOf(t *testing.T, events []event) wire.Summary {
	t.Helper()
	last := events[len(events)-1]
	if last.name != "helm" {
		t.Fatalf("the helm event must be last, got %q", last.name)
	}
	var s wire.Summary
	if err := json.Unmarshal([]byte(last.data), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The text stream is also written as a golden fixture: what the TypeScript
// client must parse. Run with HELM_UPDATE_GOLDEN=1 to rewrite it.
func TestStreamText(t *testing.T) {
	h, secret := newModelServer(t, startFake(t, &fakeUpstream{reply: textReply}))
	rec := post(h, secret, "/v1/stream", hiRequest)
	if rec.Code != 200 || rec.Header().Get("x-helm-endpoint") != "vendor/m@gw" {
		t.Fatalf("got %d, endpoint %q: %s", rec.Code, rec.Header().Get("x-helm-endpoint"), rec.Body)
	}
	events := readEvents(t, rec.Body)

	var text strings.Builder
	for _, e := range events {
		if e.name == "text-delta" {
			var p wire.OutPart
			json.Unmarshal([]byte(e.data), &p)
			text.WriteString(p.Delta)
		}
	}
	if text.String() != "Hello" {
		t.Errorf("text %q", text.String())
	}

	s := summaryOf(t, events)
	if s.Status != "ok" || s.Usage != (cost.Tokens{Input: 1000, CacheRead: 800, Output: 500}) {
		t.Errorf("summary %+v", s)
	}
	// 200 × $3 + 800 × $0.30 + 500 × $15 per MTok — oboe's Tokenlens gives the same.
	if want := int64(200*3 + 800*0.3 + 500*15); s.UpstreamCostMicroUSD != want {
		t.Errorf("cost %d µ$, want %d", s.UpstreamCostMicroUSD, want)
	}

	checkGolden(t, "stream-text.sse", events[:len(events)-1])
}

func checkGolden(t *testing.T, name string, events []event) {
	t.Helper()
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", e.name, e.data)
	}
	path := "../../testdata/wire/" + name
	if os.Getenv("HELM_UPDATE_GOLDEN") != "" {
		os.WriteFile(path, []byte(b.String()), 0o644)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with HELM_UPDATE_GOLDEN=1 to create it)", err)
	}
	if b.String() != string(want) {
		t.Errorf("stream differs from %s:\n%s", path, b.String())
	}
}

func TestStreamReasoningAndToolCall(t *testing.T) {
	h, secret := newModelServer(t, startFake(t, &fakeUpstream{reply: toolReply}))
	events := readEvents(t, post(h, secret, "/v1/stream", hiRequest).Body)

	var names []string
	var call wire.OutPart
	for _, e := range events {
		names = append(names, e.name)
		if e.name == "tool-call" {
			json.Unmarshal([]byte(e.data), &call)
		}
	}
	got := strings.Join(names, " ")
	for _, want := range []string{"reasoning-delta", "tool-input-start", "tool-input-delta", "tool-call", "finish"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if call.ToolName != "search" || call.Input != `{"q":"cats"}` {
		t.Errorf("tool call %+v", call)
	}
}

func TestStreamUpstreamRefusal(t *testing.T) {
	cases := map[string]struct {
		upstream int
		status   int
		class    string
	}{
		"rate limited: no endpoint left":  {429, 503, "no_endpoint"},
		"bad request: the caller's fault": {400, 400, "invalid_request"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h, secret := newModelServer(t, startFake(t, &fakeUpstream{status: tc.upstream}))
			rec := post(h, secret, "/v1/stream", hiRequest)
			var body errorBody
			json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != tc.status || body.Error.Class != tc.class {
				t.Fatalf("got %d %s: %s", rec.Code, body.Error.Class, rec.Body)
			}
			if len(body.Error.Attempts) != 1 || body.Error.Attempts[0].Endpoint != "vendor/m@gw" {
				t.Errorf("attempts %+v", body.Error.Attempts)
			}
		})
	}
}

func TestUnknownModelIs404(t *testing.T) {
	h, secret := newModelServer(t, "http://127.0.0.1:1")
	rec := post(h, secret, "/v1/stream", strings.Replace(hiRequest, "vendor/m", "vendor/nope", 1))
	if rec.Code != 404 {
		t.Fatalf("got %d: %s", rec.Code, rec.Body)
	}
}

func TestGenerate(t *testing.T) {
	reply := `{"id":"r1","object":"chat.completion","created":1,"model":"vendor/m",
		"choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}],
		"usage":{"prompt_tokens":10,"completion_tokens":2}}`
	fake := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, reply)
	})
	srv := httptest.NewServer(fake)
	defer srv.Close()
	h, secret := newModelServer(t, srv.URL)

	rec := post(h, secret, "/v1/generate", hiRequest)
	var res wire.GenerateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != 200 {
		t.Fatalf("got %d %v: %s", rec.Code, err, rec.Body)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "Hello" || res.FinishReason.Unified != "stop" {
		t.Errorf("content %+v, finish %+v", res.Content, res.FinishReason)
	}
	if res.Helm.Usage.Input != 10 || res.Helm.UpstreamCostMicroUSD != 10*3+2*15 {
		t.Errorf("helm %+v", res.Helm)
	}
}

// Closing the caller's connection must close the upstream's: an abandoned
// chat stops costing money.
func TestCallerHangUpClosesUpstream(t *testing.T) {
	fake := &fakeUpstream{reply: textReply[:1], gone: make(chan struct{})}
	upstreamURL := startFake(t, fake)
	h, secret := newModelServer(t, upstreamURL)
	api := httptest.NewServer(h)
	defer api.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", api.URL+"/v1/stream", strings.NewReader(hiRequest))
	setCallHeaders(req, secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	bufio.NewReader(resp.Body).ReadString('\n') // the stream is live
	cancel()
	resp.Body.Close()

	select {
	case <-fake.gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the upstream request was still open 5s after the caller left")
	}
}

func TestPolicyAndTenantStatuses(t *testing.T) {
	h, secret := newModelServer(t, "http://127.0.0.1:1")
	cases := map[string]struct {
		headers map[string]string
		status  int
		class   string
	}{
		"tenant outside the ceiling":   {map[string]string{"x-helm-tenant": "internal:me"}, 403, "tenant_not_allowed"},
		"unknown named policy":         {map[string]string{"x-helm-policy": "nope"}, 400, "unknown_policy"},
		"inline hash helm hasn't seen": {map[string]string{"x-helm-policy": "", "x-helm-policy-hash": "sha256:abc"}, 409, "policy_hash_unknown"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/stream", strings.NewReader(hiRequest))
			setCallHeaders(req, secret)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var body errorBody
			json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != tc.status || body.Error.Class != tc.class {
				t.Fatalf("got %d %s: %s", rec.Code, body.Error.Class, rec.Body)
			}
		})
	}
}
