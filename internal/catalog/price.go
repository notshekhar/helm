package catalog

import (
	"math"
	"slices"
)

// MicroUSD is money in millionths of a dollar. Integers, never floats, so
// sums of many small costs stay exact.
type MicroUSD int64

func microUSD(usd float64) MicroUSD {
	return MicroUSD(math.Round(usd * 1_000_000))
}

// Price is what WE pay an upstream, per million tokens. helm holds no
// markup; products set their own prices.
type Price struct {
	Input       MicroUSD
	Output      MicroUSD
	CacheRead   MicroUSD
	CacheWrite  MicroUSD
	Reasoning   *MicroUSD // nil: reasoning tokens are billed as output
	InputAudio  *MicroUSD
	OutputAudio *MicroUSD
	Tiers       []PriceTier // ascending by Above
}

// PriceTier replaces the base prices for a whole request whose prompt is
// longer than Above tokens.
type PriceTier struct {
	Above      int
	Input      MicroUSD
	Output     MicroUSD
	CacheRead  MicroUSD
	CacheWrite MicroUSD
}

// priceFrom converts models.dev costs. Missing cache prices fall back to the
// input price, so a cache hit or write is never recorded as free.
func priceFrom(c RawCost) Price {
	p := Price{
		Input:       microUSD(c.Input),
		Output:      microUSD(c.Output),
		CacheRead:   orMicro(c.CacheRead, microUSD(c.Input)),
		CacheWrite:  orMicro(c.CacheWrite, microUSD(c.Input)),
		Reasoning:   optionalMicro(c.Reasoning),
		InputAudio:  optionalMicro(c.InputAudio),
		OutputAudio: optionalMicro(c.OutputAudio),
	}
	for _, t := range c.Tiers {
		if t.Tier.Type != "context" || t.Tier.Size <= 0 {
			continue
		}
		p.Tiers = append(p.Tiers, PriceTier{
			Above:      t.Tier.Size,
			Input:      orMicro(t.Input, p.Input),
			Output:     orMicro(t.Output, p.Output),
			CacheRead:  orMicro(t.CacheRead, p.CacheRead),
			CacheWrite: orMicro(t.CacheWrite, p.CacheWrite),
		})
	}
	slices.SortFunc(p.Tiers, func(a, b PriceTier) int { return a.Above - b.Above })
	return p
}

func orMicro(usd *float64, fallback MicroUSD) MicroUSD {
	if usd == nil {
		return fallback
	}
	return microUSD(*usd)
}

func optionalMicro(usd *float64) *MicroUSD {
	if usd == nil {
		return nil
	}
	m := microUSD(*usd)
	return &m
}
