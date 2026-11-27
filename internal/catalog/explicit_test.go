package catalog

import (
	"slices"
	"testing"
)

func TestExplicitModels(t *testing.T) {
	sonnet := chat("Claude Sonnet", "anthropic/claude-sonnet-5-5")
	sonnet.Limit.Context = 200_000
	raw := Raw{"openrouter": {Models: map[string]RawModel{
		"anthropic/claude-sonnet-5-5": sonnet,
		"acme/listed":                 chat("Listed", "acme/listed"),
	}}}
	sources := []Source{
		{Upstream: "openrouter", CatalogKey: "openrouter", Models: []Explicit{
			{Model: "acme/listed", UpstreamModel: "acme/listed-v2"}, // replaces the listing
		}},
		{Upstream: "prox", Free: true, Models: []Explicit{
			{Model: "anthropic/claude-sonnet-5-5", UpstreamModel: "claude-sonnet-5-5"},
			{Model: "local/brand-new", UpstreamModel: "brand-new"},
		}},
		{Upstream: "ollama", Models: []Explicit{
			{Model: "local/unpriced", UpstreamModel: "unpriced"},
			{Model: "local/priced", UpstreamModel: "priced", Price: &PricePatch{Input: ptr(MicroUSD(5)), Output: ptr(MicroUSD(7))}},
		}},
	}
	cat := Build(raw, sources, nil)

	eps := cat.Endpoints("anthropic/claude-sonnet-5-5")
	if len(eps) != 2 || eps[1].Upstream != "prox" {
		t.Fatalf("prox comes after the listing: %+v", eps)
	}
	if p := eps[1]; p.UpstreamModel != "claude-sonnet-5-5" || p.Name != "Claude Sonnet" || p.Limits.Context != 200_000 || p.Price.Input != 0 || p.Price.Output != 0 {
		t.Errorf("a prox row takes the listing's details at price 0: %+v", p)
	}
	if eps[0].Price.Input == 0 {
		t.Error("the listing keeps its own price")
	}
	if listed := cat.Endpoints("acme/listed"); len(listed) != 1 || listed[0].UpstreamModel != "acme/listed-v2" {
		t.Errorf("an explicit row replaces the listing on its upstream: %+v", listed)
	}
	if bare := cat.Endpoints("local/brand-new"); len(bare) != 1 || !bare[0].Caps.Tools || bare[0].Kind != KindLanguage {
		t.Errorf("an unknown model on a free upstream is a plain text model: %+v", bare)
	}
	if cat.Endpoints("local/unpriced") != nil || !slices.Contains(cat.Unmapped(), Unmapped{Upstream: "ollama", UpstreamModel: "unpriced", Reason: "no price"}) {
		t.Error("an unknown model with no price can't be served: its cost couldn't be recorded")
	}
	if priced := cat.Endpoints("local/priced"); len(priced) != 1 || priced[0].Price.Output != 7 {
		t.Errorf("a row's own price: %+v", priced)
	}
}

func TestExplicitCheck(t *testing.T) {
	bad := map[string]Explicit{
		"no vendor":         {Model: "sonnet", UpstreamModel: "s"},
		"upper case":        {Model: "Anthropic/Sonnet", UpstreamModel: "s"},
		"no upstream model": {Model: "anthropic/sonnet"},
	}
	for name, e := range bad {
		if e.Check() == nil {
			t.Errorf("%s: should be refused", name)
		}
	}
	if err := (Explicit{Model: "anthropic/sonnet", UpstreamModel: "sonnet"}).Check(); err != nil {
		t.Error(err)
	}
}
