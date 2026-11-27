package cost

import (
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/catalog"
)

func ptr(n int64) *int64 { return &n }

// sonnet is $3 in, $15 out, $0.30 cache read, $3.75 cache write per MTok,
// and $6 / $22.50 above 200k prompt tokens.
var sonnet = catalog.Price{
	Input: 3_000_000, Output: 15_000_000, CacheRead: 300_000, CacheWrite: 3_750_000,
	Tiers: []catalog.PriceTier{{Above: 200_000, Input: 6_000_000, Output: 22_500_000, CacheRead: 600_000, CacheWrite: 7_500_000}},
}

func TestOf(t *testing.T) {
	reasoningPrice := catalog.MicroUSD(1_000_000)
	withReasoning := sonnet
	withReasoning.Reasoning = &reasoningPrice

	cases := map[string]struct {
		tokens Tokens
		price  catalog.Price
		want   catalog.MicroUSD
	}{
		"plain": {Tokens{Input: 1000, Output: 500}, sonnet, 3000 + 7500},
		"cache read is part of input, billed once at the cache price": {
			Tokens{Input: 1000, CacheRead: 800, Output: 0}, sonnet, 200*3 + 800*3/10},
		"cache write billed at its own price": {
			Tokens{Input: 1000, CacheWrite: 1000}, sonnet, 3750},
		"reasoning is part of output, never billed twice": {
			Tokens{Input: 0, Output: 1000, Reasoning: 600}, sonnet, 15_000},
		"reasoning at its own price when the model has one": {
			Tokens{Output: 1000, Reasoning: 600}, withReasoning, 400*15 + 600*1},
		"over a tier, the whole call takes the tier's price": {
			Tokens{Input: 200_001, Output: 1000}, sonnet, (200_001*6_000_000 + 1000*22_500_000 + 500_000) / 1_000_000},
		"at the threshold, still the base price": {
			Tokens{Input: 200_000}, sonnet, 600_000},
		"a reported cache figure above input is capped": {
			Tokens{Input: 100, CacheRead: 500}, sonnet, 30},
		"free endpoint": {Tokens{Input: 1000, Output: 1000}, catalog.Price{}, 0},
		"rounds once, to the nearest micro-dollar": {
			Tokens{Input: 1, Output: 1}, catalog.Price{Input: 300_000, Output: 300_000}, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := Of(tc.tokens, tc.price); got != tc.want {
				t.Errorf("got %d µ$, want %d", got, tc.want)
			}
		})
	}
}

func TestFromUsage(t *testing.T) {
	full := FromUsage(provider.Usage{
		InputTokens:  provider.InputTokens{Total: ptr(1000), CacheRead: ptr(800)},
		OutputTokens: provider.OutputTokens{Total: ptr(300), Reasoning: ptr(100)},
	})
	if full != (Tokens{Input: 1000, CacheRead: 800, Output: 300, Reasoning: 100}) {
		t.Errorf("reported totals: %+v", full)
	}

	parts := FromUsage(provider.Usage{
		InputTokens:  provider.InputTokens{NoCache: ptr(200), CacheRead: ptr(800)},
		OutputTokens: provider.OutputTokens{Text: ptr(200), Reasoning: ptr(100)},
	})
	if parts.Input != 1000 || parts.Output != 300 {
		t.Errorf("totals rebuilt from parts: %+v", parts)
	}

	if FromUsage(provider.Usage{}) != (Tokens{}) {
		t.Error("nothing reported should be all zero")
	}
}
