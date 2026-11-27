// Package cost prices one model call: tokens × the endpoint's price, in
// micro-dollars. The rules match oboe's Tokenlens.getCost, so the two ledgers
// agree while oboe moves onto helm.
package cost

import (
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/catalog"
)

// Tokens is what one call used, with the AI SDK's overlaps: Input includes
// the cached tokens, Output includes the reasoning tokens.
type Tokens struct {
	Input      int64 `json:"inputTokens"`
	CacheRead  int64 `json:"cachedInputTokens"`
	CacheWrite int64 `json:"cacheWriteTokens"`
	Output     int64 `json:"outputTokens"`
	Reasoning  int64 `json:"reasoningTokens"`
}

// FromUsage reads a provider's usage report. Figures it didn't report are 0.
func FromUsage(u provider.Usage) Tokens {
	in := u.InputTokens
	t := Tokens{
		CacheRead:  value(in.CacheRead),
		CacheWrite: value(in.CacheWrite),
		Output:     value(u.OutputTokens.Total),
		Reasoning:  value(u.OutputTokens.Reasoning),
	}
	t.Input = value(in.Total)
	if in.Total == nil {
		t.Input = value(in.NoCache) + t.CacheRead + t.CacheWrite
	}
	if u.OutputTokens.Total == nil {
		t.Output = value(u.OutputTokens.Text) + t.Reasoning
	}
	return t
}

// Of prices tokens at p. Every part is summed before the one division, so
// rounding happens once per call, not once per part.
func Of(t Tokens, p catalog.Price) catalog.MicroUSD {
	r := ratesFor(p, t.Input)

	cacheRead := min(t.CacheRead, t.Input)
	cacheWrite := min(t.CacheWrite, t.Input-cacheRead)
	uncached := t.Input - cacheRead - cacheWrite
	reasoning := min(t.Reasoning, t.Output)
	text := t.Output - reasoning

	perMTok := uncached*int64(r.input) +
		cacheRead*int64(r.cacheRead) +
		cacheWrite*int64(r.cacheWrite) +
		text*int64(r.output) +
		reasoning*int64(r.reasoning)
	return catalog.MicroUSD((perMTok + 500_000) / 1_000_000)
}

type rates struct {
	input, cacheRead, cacheWrite, output, reasoning catalog.MicroUSD
}

// ratesFor picks the base prices or, when the prompt is longer than a
// tier's threshold, the highest such tier's — for the whole call. Reasoning
// keeps its own price when the model has one, else bills as output.
func ratesFor(p catalog.Price, promptTokens int64) rates {
	r := rates{p.Input, p.CacheRead, p.CacheWrite, p.Output, 0}
	for _, tier := range p.Tiers { // ascending, so the last match wins
		if promptTokens > int64(tier.Above) {
			r = rates{tier.Input, tier.CacheRead, tier.CacheWrite, tier.Output, 0}
		}
	}
	r.reasoning = r.output
	if p.Reasoning != nil {
		r.reasoning = *p.Reasoning
	}
	return r
}

func value(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}
