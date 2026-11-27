package caller

import (
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

func TestDefaultCeilings(t *testing.T) {
	c, err := DefaultCeilings()
	if err != nil {
		t.Fatal(err)
	}
	prox := catalog.Endpoint{Model: "anthropic/claude-sonnet-4-5", Upstream: "prox", Kind: catalog.KindLanguage}
	if c["oboe"].AllowsEndpoint(prox) || c["market"].AllowsEndpoint(prox) {
		t.Error("only internal may ever reach prox")
	}
	if !c["internal"].AllowsEndpoint(prox) {
		t.Error("internal reaches everything")
	}
	if c["oboe"].AllowsTenant("internal:me") || !c["oboe"].AllowsTenant("oboe:user:42") {
		t.Error("oboe may only label oboe:* tenants")
	}
	if c["market"].InlinePolicies {
		t.Error("the market starts with inline policies off")
	}
}

func TestCeilingCapsPriceAndKind(t *testing.T) {
	capped := Ceiling{Upstreams: []string{"*"}, Models: []string{"*"}, Kinds: []string{"language"}, MaxPrice: &match.PriceCap{OutputPerMTok: ptr(80.0)}}
	ep := catalog.Endpoint{Model: "acme/m", Upstream: "vercel", Kind: catalog.KindLanguage, Price: catalog.Price{Output: 80_000_000}}
	if !capped.AllowsEndpoint(ep) {
		t.Error("$80/MTok output is within an $80 cap")
	}
	ep.Price.Output++
	if capped.AllowsEndpoint(ep) {
		t.Error("above it is not")
	}
	ep.Price.Output, ep.Kind = 0, catalog.KindVideo
	if capped.AllowsEndpoint(ep) {
		t.Error("a kind outside the ceiling is not")
	}
}

func ptr[T any](v T) *T { return &v }

func TestCheckCeilings(t *testing.T) {
	_, hash, _ := NewSecret()
	r, _ := registry("obeo:" + hash)
	c, _ := DefaultCeilings()
	if err := CheckCeilings(r, c); err == nil || !strings.Contains(err.Error(), "obeo") {
		t.Fatalf("a misspelt caller must fail boot, got %v", err)
	}
}
