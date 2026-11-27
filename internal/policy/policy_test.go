package policy

import (
	"errors"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
)

func ptr[T any](v T) *T { return &v }

// testCatalog: claude on vercel + openrouter + prox, a cheap tool-less
// llama on groq + openrouter, and gemini on vercel.
func testCatalog() *catalog.Catalog {
	claude := catalog.RawModel{Name: "Claude", Canonical: "anthropic/claude-sonnet-4-5", ToolCall: ptr(true),
		Cost: &catalog.RawCost{Input: 3, Output: 15}, Limit: catalog.RawLimit{Context: 200_000}}
	llama := catalog.RawModel{Name: "Llama", Canonical: "meta/llama-3-3-70b", ToolCall: ptr(false),
		Cost: &catalog.RawCost{Input: 0.5, Output: 0.8}}
	gemini := catalog.RawModel{Name: "Gemini", Canonical: "google/gemini-3-pro", ToolCall: ptr(true),
		Cost: &catalog.RawCost{Input: 2, Output: 12}}
	raw := catalog.Raw{
		"vercel":     {Models: map[string]catalog.RawModel{"anthropic/claude-sonnet-4-5": claude, "google/gemini-3-pro": gemini}},
		"openrouter": {Models: map[string]catalog.RawModel{"anthropic/claude-sonnet-4-5": claude, "meta/llama-3-3-70b": llama}},
		"groq":       {Models: map[string]catalog.RawModel{"meta/llama-3-3-70b": llama}},
		"prox":       {Models: map[string]catalog.RawModel{"anthropic/claude-sonnet-4-5": claude}},
	}
	return catalog.Build(raw, sources("vercel", "openrouter", "groq", "prox"), nil)
}

// sources lists upstreams whose catalog key is their own id.
func sources(ids ...string) []catalog.Source {
	var out []catalog.Source
	for _, id := range ids {
		out = append(out, catalog.Source{Upstream: id, CatalogKey: id})
	}
	return out
}

var testUpstreams = map[string]bool{"vercel": true, "openrouter": true, "groq": true, "prox": true}

var everything = caller.Ceiling{Upstreams: []string{"*"}, Models: []string{"*"}, Tenants: []string{"*"}}

func mustParse(t *testing.T, s string) *Policy {
	t.Helper()
	p, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(testCatalog(), testUpstreams); err != nil {
		t.Fatal(err)
	}
	return p
}

func upstreamsOf(eps []catalog.Endpoint) string {
	var names []string
	for _, ep := range eps {
		names = append(names, ep.Upstream)
	}
	return strings.Join(names, ",")
}

func plan(t *testing.T, p *Policy, ceiling caller.Ceiling, req Request) Plan {
	t.Helper()
	if req.Kind == "" {
		req.Kind = catalog.KindLanguage
	}
	pl, err := p.Plan(testCatalog(), ceiling, req)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func TestRuleOrdersEndpoints(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"rules":[
		{"name":"claude","match":{"model":"anthropic/*"},"endpoints":["openrouter","vercel"]},
		{"name":"rest","match":{}}]}`)
	pl := plan(t, p, everything, Request{Model: "anthropic/claude-sonnet-4-5"})
	if pl.Rule != "claude" || upstreamsOf(pl.Candidates) != "openrouter,vercel" {
		t.Fatalf("rule %s, order %s", pl.Rule, upstreamsOf(pl.Candidates))
	}
	if len(pl.Dropped) != 1 || pl.Dropped[0].By != "rule:claude" {
		t.Errorf("prox isn't listed, so the rule drops it: %+v", pl.Dropped)
	}
}

func TestStarPlacesTheRest(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"endpoints":["prox","*"]}]}`)
	if got := upstreamsOf(plan(t, p, everything, Request{Model: "anthropic/claude-sonnet-4-5"}).Candidates); got != "prox,vercel,openrouter" {
		t.Errorf("got %s", got)
	}
}

// A policy naming prox can't reach it through a ceiling without prox.
func TestCeilingAlwaysWins(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"endpoints":["prox","*"]}]}`)
	oboe := caller.Ceiling{Upstreams: []string{"vercel", "openrouter"}, Models: []string{"*"}}
	pl := plan(t, p, oboe, Request{Model: "anthropic/claude-sonnet-4-5"})
	if got := upstreamsOf(pl.Candidates); got != "vercel,openrouter" {
		t.Errorf("got %s", got)
	}
	if pl.Dropped[0].Endpoint != "anthropic/claude-sonnet-4-5@prox" || pl.Dropped[0].By != "ceiling" {
		t.Errorf("dropped %+v", pl.Dropped)
	}
}

func TestDenyAndNeeds(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"deny":[{"upstreams":["groq"]}]}`)
	pl := plan(t, p, everything, Request{Model: "meta/llama-3-3-70b", Needs: Needs{Tools: true}})
	if len(pl.Candidates) != 0 {
		t.Fatalf("llama has no tools and groq is denied: %s", upstreamsOf(pl.Candidates))
	}
	by := map[string]string{}
	for _, d := range pl.Dropped {
		by[d.Endpoint] = d.By
	}
	if by["meta/llama-3-3-70b@groq"] != "deny[0]" || by["meta/llama-3-3-70b@openrouter"] != "needs:tools" {
		t.Errorf("dropped %+v", by)
	}
}

func TestContextNeed(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"]}`)
	pl := plan(t, p, everything, Request{Model: "anthropic/claude-sonnet-4-5", Needs: Needs{InputTokens: 199_000, MaxOutput: 8_000}})
	if len(pl.Candidates) != 0 {
		t.Errorf("207k tokens can't fit a 200k context")
	}
}

func TestModelGates(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["anthropic/*"]}`)
	_, err := p.Plan(testCatalog(), everything, Request{Model: "google/gemini-3-pro", Kind: catalog.KindLanguage})
	if !errors.Is(err, ErrModelNotInPolicy) {
		t.Errorf("not in the policy: %v", err)
	}
	noClaude := caller.Ceiling{Upstreams: []string{"*"}, Models: []string{"google/*"}}
	_, err = p.Plan(testCatalog(), noClaude, Request{Model: "anthropic/claude-sonnet-4-5", Kind: catalog.KindLanguage})
	if !errors.Is(err, ErrModelNotInPolicy) {
		t.Errorf("outside the ceiling looks the same as outside the policy: %v", err)
	}
	_, err = p.Plan(testCatalog(), everything, Request{Model: "acme/nope", Kind: catalog.KindLanguage})
	if !errors.Is(err, ErrUnknownModel) {
		t.Errorf("unknown: %v", err)
	}
}

// An alias is the one place helm may switch model: first model's
// endpoints, then the second's.
func TestAlias(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"aliases":{"auto":["anthropic/claude-sonnet-4-5","google/gemini-3-pro"]},
		"rules":[{"name":"auto","match":{"model":"auto"},"endpoints":["vercel"]}]}`)
	pl := plan(t, p, everything, Request{Model: "auto"})
	var got []string
	for _, ep := range pl.Candidates {
		got = append(got, ep.ID())
	}
	if strings.Join(got, " ") != "anthropic/claude-sonnet-4-5@vercel google/gemini-3-pro@vercel" || pl.Rule != "auto" {
		t.Errorf("rule %s, got %v", pl.Rule, got)
	}
}

func TestSettings(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],
		"defaults":{"retry":{"maxAttempts":2},"timeouts":{"firstToken":"20s"}},
		"rules":[{"name":"r","match":{},"sticky":"conversation","timeouts":{"total":"2m"}}]}`)
	s := plan(t, p, everything, Request{Model: "anthropic/claude-sonnet-4-5"}).Settings
	if s.MaxAttempts != 2 || s.FirstToken.Seconds() != 20 || s.Total.Minutes() != 2 || s.Idle.Seconds() != 90 || !s.Sticky {
		t.Errorf("settings %+v", s)
	}
	if !s.RetriesOn("rate_limit") || s.RetriesOn("invalid_request") {
		t.Error("retry upstream trouble, never a bad request")
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]string{
		"unknown field":        `{"name":"t","models":["*"],"denny":[]}`,
		"no models":            `{"name":"t","models":[]}`,
		"glob matches nothing": `{"name":"t","models":["acme/*"]}`,
		"model left with none": `{"name":"t","models":["meta/llama-3-3-70b"],"deny":[{"models":["meta/*"]}]}`,
		"unknown upstream":     `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"endpoints":["anthropic-direct"]}]}`,
		"alias to outside":     `{"name":"t","models":["anthropic/*"],"aliases":{"auto":["google/gemini-3-pro"]}}`,
		"unknown strategy":     `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"strategy":"vibes"}]}`,
		"weighted, no weights": `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"strategy":"weighted"}]}`,
		"zero weight":          `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"strategy":"weighted","weights":{"vercel":0}}]}`,
		"weights off weighted": `{"name":"t","models":["*"],"rules":[{"name":"r","match":{},"weights":{"vercel":1}}]}`,
		"too many attempts":    `{"name":"t","models":["*"],"defaults":{"retry":{"maxAttempts":7}}}`,
		"retry a bad request":  `{"name":"t","models":["*"],"defaults":{"retry":{"maxAttempts":2,"on":["invalid_request"]}}}`,
		"first token > total":  `{"name":"t","models":["*"],"defaults":{"timeouts":{"firstToken":"5m","total":"1m"}}}`,
		"total over an hour":   `{"name":"t","models":["*"],"defaults":{"timeouts":{"total":"2h"}}}`,
		"bad duration":         `{"name":"t","models":["*"],"defaults":{"timeouts":{"total":"soon"}}}`,
		"unknown need":         `{"name":"t","models":["*"],"rules":[{"name":"r","match":{"needs":["telepathy"]}}]}`,
		"rule without a name":  `{"name":"t","models":["*"],"rules":[{"match":{}}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := Parse([]byte(body))
			if err == nil {
				err = p.Validate(testCatalog(), testUpstreams)
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
		})
	}
}

func TestNarrowing(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"defaults":{"narrowing":true}}`)
	claude := Request{Model: "anthropic/claude-sonnet-4-5"}

	only := claude
	only.Narrow = &Narrowing{Only: []string{"openrouter"}}
	if got := upstreamsOf(plan(t, p, everything, only).Candidates); got != "openrouter" {
		t.Errorf("only: %s", got)
	}
	order := claude
	order.Narrow = &Narrowing{Order: []string{"prox", "openrouter"}, Ignore: []string{"vercel"}}
	if got := upstreamsOf(plan(t, p, everything, order).Candidates); got != "prox,openrouter" {
		t.Errorf("order + ignore: %s", got)
	}
}

// Narrowing removes and reorders; it never brings back what the ceiling
// or the policy took away.
func TestNarrowingCantAdd(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"],"defaults":{"narrowing":true}}`)
	oboe := caller.Ceiling{Upstreams: []string{"vercel", "openrouter"}, Models: []string{"*"}}
	req := Request{Model: "anthropic/claude-sonnet-4-5", Narrow: &Narrowing{Only: []string{"prox"}}}
	if got := plan(t, p, oboe, req).Candidates; len(got) != 0 {
		t.Errorf("only prox under a ceiling without prox is nothing, got %s", upstreamsOf(got))
	}
}

// Sorting reorders one model's endpoints; an alias still tries its models
// in the order it lists them.
func TestSortByPrice(t *testing.T) {
	model := func(in float64) catalog.RawModel {
		return catalog.RawModel{Name: "M", Canonical: "acme/m", Cost: &catalog.RawCost{Input: in, Output: in}}
	}
	cat := catalog.Build(catalog.Raw{
		"dear":  {Models: map[string]catalog.RawModel{"acme/m": model(5)}},
		"cheap": {Models: map[string]catalog.RawModel{"acme/m": model(1)}},
	}, sources("dear", "cheap"), nil)
	p := &Policy{Name: "t", Models: []string{"*"}, Defaults: Defaults{Narrowing: true}}
	pl, err := p.Plan(cat, everything, Request{Model: "acme/m", Kind: catalog.KindLanguage, Narrow: &Narrowing{Sort: "price"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := upstreamsOf(pl.Candidates); got != "cheap,dear" {
		t.Errorf("cheapest first, got %s", got)
	}
}

func TestNarrowingNeedsTheOptIn(t *testing.T) {
	p := mustParse(t, `{"name":"t","models":["*"]}`)
	_, err := p.Plan(testCatalog(), everything, Request{Model: "anthropic/claude-sonnet-4-5", Kind: catalog.KindLanguage, Narrow: &Narrowing{Only: []string{"vercel"}}})
	if !errors.Is(err, ErrNoNarrowing) {
		t.Errorf("got %v", err)
	}
}
