package adapter

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// The table from oboe's thinking.util: every effort on every dialect.
func TestReasoningDialects(t *testing.T) {
	efforts := []provider.ReasoningEffort{
		provider.ReasoningNone, provider.ReasoningMinimal, provider.ReasoningLow,
		provider.ReasoningMedium, provider.ReasoningHigh, provider.ReasoningXHigh,
	}
	want := map[string][]string{ // per effort above: the effort pigo sends | the options block
		"openrouter": {
			`provider-default|{"openrouter":{"reasoning":{"enabled":false}}}`,
			`provider-default|{"openrouter":{"reasoning":{"effort":"low"}}}`,
			`provider-default|{"openrouter":{"reasoning":{"effort":"low"}}}`,
			`provider-default|{"openrouter":{"reasoning":{"effort":"medium"}}}`,
			`provider-default|{"openrouter":{"reasoning":{"effort":"high"}}}`,
			`provider-default|{"openrouter":{"reasoning":{"effort":"high"}}}`,
		},
		"effort": {"provider-default|{}", "low|{}", "low|{}", "medium|{}", "high|{}", "high|{}"},
		"native": {"none|{}", "minimal|{}", "low|{}", "medium|{}", "high|{}", "xhigh|{}"},
		"none":   {"provider-default|{}", "provider-default|{}", "provider-default|{}", "provider-default|{}", "provider-default|{}", "provider-default|{}"},
	}
	for dialect, rows := range want {
		for i, effort := range efforts {
			got := dialects[dialect](provider.CallOptions{Reasoning: effort}, "openrouter")
			options, _ := json.Marshal(got.ProviderOptions)
			if s := string(got.Reasoning) + "|" + string(options); s != rows[i] {
				t.Errorf("%s/%s: got %s, want %s", dialect, effort, s, rows[i])
			}
		}
	}
}

func TestCallersOwnReasoningOptionWins(t *testing.T) {
	mine := provider.ProviderOptions{"openrouter": {"reasoning": map[string]any{"max_tokens": 2000}}}
	got := openRouterDialect(provider.CallOptions{Reasoning: provider.ReasoningHigh, ProviderOptions: mine}, "openrouter")
	if got.ProviderOptions["openrouter"]["reasoning"].(map[string]any)["max_tokens"] != 2000 {
		t.Error("the caller's providerOptions are not overwritten")
	}
	if _, touched := mine["openrouter"]["effort"]; touched {
		t.Error("the caller's map is never mutated")
	}
}

func TestUnknownDialectIsNotReady(t *testing.T) {
	up := gateway("https://gw.example")
	up.Options.Reasoning = "telepathy"
	if err := New(env(map[string]string{"GW_KEY": "k"})).Ready(up); err == nil {
		t.Error("an upstream with an unknown reasoning option can't be called")
	}
}

// What an OpenRouter-style upstream receives: its reasoning object, and no
// reasoning_effort beside it.
func TestOpenRouterBody(t *testing.T) {
	bodies := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"r","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	up := gateway(srv.URL)
	up.ID, up.Options.Reasoning, up.Options.ReportCost = "openrouter", "openrouter", true
	model, err := New(env(map[string]string{"GW_KEY": "k"})).LanguageModel(up, "anthropic/claude-sonnet-4.5")
	if err != nil {
		t.Fatal(err)
	}
	_, err = model.DoGenerate(context.Background(), provider.CallOptions{
		Prompt:    provider.Prompt{provider.UserMessage{Content: []provider.UserPart{provider.TextPart{Text: "hi"}}}},
		Reasoning: provider.ReasoningXHigh,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := <-bodies
	if !strings.Contains(body, `"reasoning":{"effort":"high"}`) || strings.Contains(body, "reasoning_effort") ||
		!strings.Contains(body, `"usage":{"include":true}`) {
		t.Errorf("body %s", body)
	}
}
