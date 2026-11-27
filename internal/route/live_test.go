package route

import (
	"context"
	"math"
	"os"
	"testing"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/upstream"
)

// One real call through OpenRouter (a fraction of a cent): helm's computed
// cost must be within 2% of what OpenRouter says it charged (build-plan
// H5). Opt-in, with its own variable so a key in the environment never
// spends money by accident:
//
//	HELM_LIVE_OPENROUTER_KEY=sk-or-… go test -run Live ./internal/route
func TestLiveOpenRouterCostMatches(t *testing.T) {
	key := os.Getenv("HELM_LIVE_OPENROUTER_KEY")
	if key == "" {
		t.Skip("HELM_LIVE_OPENROUTER_KEY not set")
	}
	raw, err := catalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	seed, _ := upstream.DefaultSeed()
	var openrouter []upstream.Upstream
	for _, u := range seed {
		if u.ID == "openrouter" {
			openrouter = append(openrouter, u)
		}
	}
	sink := &sink{}
	r := New(Deps{
		Snapshots: holderWith(raw, openrouter, map[caller.ID]caller.Ceiling{"internal": {Upstreams: []string{"*"}, Models: []string{"*"}, Tenants: []string{"*"}}}),
		Models:    adapter.New(adapter.EnvCredentials(func(string) string { return key })),
		Usage:     sink,
	})
	maxOut := int64(64)
	call := Call{Caller: "internal", Tenant: "internal:live-test", PolicyName: "default", Model: "openai/gpt-4o-mini",
		Options: provider.CallOptions{MaxOutputTokens: &maxOut, Prompt: provider.Prompt{provider.UserMessage{
			Content: []provider.UserPart{provider.TextPart{Text: "Name three colours, one word each."}}}}}}

	if _, _, err := r.Generate(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	e := sink.events[0]
	if e.ReportedCostMicroUSD == nil {
		t.Fatal("OpenRouter reported no cost")
	}
	computed, reported := float64(e.CostMicroUSD), float64(*e.ReportedCostMicroUSD)
	t.Logf("tokens in %d out %d: computed %v µ$, reported %v µ$", e.InputTokens, e.OutputTokens, computed, reported)
	if math.Abs(computed-reported) > 0.02*reported+1 { // +1 µ$: both sides round to whole micro-dollars
		t.Errorf("computed cost is more than 2%% off what OpenRouter charged")
	}
}
