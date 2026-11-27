package adapter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/upstream"
)

// Each wire format calls its own path with the upstream's key in its own
// header. The fake refuses the call; reaching it the right way is the test.
func TestEveryAdapterReachesItsUpstream(t *testing.T) {
	cases := map[string]struct {
		basePath, path, header, value string
	}{
		"openaicompat":    {"/v1", "/v1/chat/completions", "Authorization", "Bearer k-1"},
		"anthropic":       {"", "/v1/messages", "x-api-key", "k-1"},
		"google":          {"/v1beta", "/v1beta/models/m-1:generateContent", "x-goog-api-key", "k-1"},
		"openairesponses": {"/v1", "/v1/responses", "Authorization", "Bearer k-1"},
	}
	for adapter, tc := range cases {
		t.Run(adapter, func(t *testing.T) {
			var path, key string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path, key = r.URL.Path, r.Header.Get(tc.header)
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer srv.Close()

			up := upstream.Upstream{ID: "up", Adapter: adapter, BaseURL: srv.URL + tc.basePath, Credential: "env:K", Enabled: true}
			if err := up.Validate(); err != nil {
				t.Fatal(err)
			}
			model, err := New(env(map[string]string{"K": "k-1"})).LanguageModel(up, "m-1")
			if err != nil {
				t.Fatal(err)
			}
			_, err = model.DoGenerate(context.Background(), provider.CallOptions{
				Prompt: provider.Prompt{provider.UserMessage{Content: []provider.UserPart{provider.TextPart{Text: "hi"}}}},
			})
			if err == nil {
				t.Fatal("want the fake's 429")
			}
			if path != tc.path || key != tc.value {
				t.Fatalf("called %s with %s=%q, want %s with %q", path, tc.header, key, tc.path, tc.value)
			}
		})
	}
}
