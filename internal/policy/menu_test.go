package policy

import (
	"testing"

	"github.com/notshekhar/helm/internal/caller"
)

func TestMenuRespectsPolicyCeilingAndDeny(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["anthropic/*","meta/*"],
		"deny":[{"upstreams":["groq"],"tenant":"oboe:free:*"}],
		"rules":[{"name":"claude","match":{"model":"anthropic/*"},"endpoints":["openrouter","vercel"]}]}`)
	oboe := caller.Ceiling{Upstreams: []string{"vercel", "openrouter", "groq"}, Models: []string{"*"}, Tenants: []string{"oboe:*"}}

	menu := p.Menu(testCatalog(), oboe, "oboe:free:1")
	if len(menu) != 2 {
		t.Fatalf("models: %v", menu)
	}
	// The rule's order; prox is outside the ceiling and the rule.
	if got := upstreamsOf(menu["anthropic/claude-sonnet-4-5"]); got != "openrouter,vercel" {
		t.Errorf("claude: %s", got)
	}
	// groq denied for free tenants; gemini isn't in the policy.
	if got := upstreamsOf(menu["meta/llama-3-3-70b"]); got != "openrouter" {
		t.Errorf("llama free: %s", got)
	}
	if got := upstreamsOf(p.Menu(testCatalog(), oboe, "oboe:paid:1")["meta/llama-3-3-70b"]); got != "openrouter,groq" {
		t.Errorf("llama paid: %s", got)
	}
}

// A rule that only some requests hit (tool calls) still adds its
// endpoints; the first rule every request hits ends the walk.
func TestMenuCountsConditionalRules(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["anthropic/*"],"rules":[
		{"name":"tools","match":{"needs":["tools"]},"endpoints":["prox"]},
		{"name":"plain","match":{},"endpoints":["vercel"]},
		{"name":"never","match":{},"endpoints":["openrouter"]}]}`)
	if got := upstreamsOf(p.Menu(testCatalog(), everything, "x")["anthropic/claude-sonnet-4-5"]); got != "prox,vercel" {
		t.Errorf("claude: %s", got)
	}
}

func TestMenuDropsModelsWithNoEndpointLeft(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"]}`)
	onlyGroq := caller.Ceiling{Upstreams: []string{"groq"}, Models: []string{"*"}, Tenants: []string{"*"}}
	menu := p.Menu(testCatalog(), onlyGroq, "x")
	if len(menu) != 1 || menu["meta/llama-3-3-70b"] == nil {
		t.Errorf("menu: %v", menu)
	}
}
