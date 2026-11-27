package adapter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/upstream"
)

func env(vars map[string]string) EnvCredentials {
	return func(k string) string { return vars[k] }
}

func gateway(url string) upstream.Upstream {
	return upstream.Upstream{ID: "gw", Adapter: "openaicompat", BaseURL: url, Credential: "env:GW_KEY", Enabled: true}
}

// The model talks to the upstream's base URL with the upstream's key, asks
// for the upstream's model id, and makes exactly one attempt.
func TestOpenAICompatCall(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k-123" {
			t.Errorf("got %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"message":"slow down"}}`))
	}))
	defer srv.Close()

	f := New(env(map[string]string{"GW_KEY": "k-123"}))
	model, err := f.LanguageModel(gateway(srv.URL+"/v1"), "vendor/model-1")
	if err != nil {
		t.Fatal(err)
	}
	if model.ModelID() != "vendor/model-1" || model.Provider() != "gw" {
		t.Errorf("model %s on %s", model.ModelID(), model.Provider())
	}
	_, err = model.DoGenerate(context.Background(), provider.CallOptions{
		Prompt: provider.Prompt{provider.UserMessage{Content: []provider.UserPart{provider.TextPart{Text: "hi"}}}},
	})
	if err == nil {
		t.Fatal("want the 429")
	}
	if calls.Load() != 1 {
		t.Errorf("pigo retried inside the attempt: %d calls", calls.Load())
	}
}

func TestProviderReusedUntilKeyChanges(t *testing.T) {
	vars := map[string]string{"GW_KEY": "one"}
	f := New(env(vars))
	up := gateway("https://gw.example/v1")

	first, _ := f.provider(up)
	again, _ := f.provider(up)
	vars["GW_KEY"] = "two"
	rotated, _ := f.provider(up)
	if first != again || first == rotated {
		t.Error("want one provider per upstream, rebuilt when its key changes")
	}
}

func TestReadyNamesTheMissingKey(t *testing.T) {
	f := New(env(map[string]string{"GW_KEY": "k"}))
	if err := f.Ready(gateway("https://a.example")); err != nil {
		t.Fatal(err)
	}
	b := gateway("https://b.example")
	b.Credential = "env:B_KEY"
	if err := f.Ready(b); err == nil || !strings.Contains(err.Error(), "B_KEY") {
		t.Fatalf("want the missing key named, got %v", err)
	}
}
