package catalog

import "testing"

func usd(v float64) *float64 { return &v }

func TestPriceFrom(t *testing.T) {
	p := priceFrom(RawCost{
		Input: 3, Output: 15, CacheRead: usd(0.3),
		Tiers: []RawTier{
			tier(1_000_000, usd(10), nil),
			tier(200_000, usd(6), usd(22.5)),
		},
	})
	if p.Input != 3_000_000 || p.Output != 15_000_000 || p.CacheRead != 300_000 {
		t.Errorf("base prices: %+v", p)
	}
	if p.CacheWrite != p.Input {
		t.Errorf("a missing cache-write price must fall back to input, got %d", p.CacheWrite)
	}
	if p.Reasoning != nil {
		t.Error("no reasoning price means reasoning bills as output (nil)")
	}
	if len(p.Tiers) != 2 || p.Tiers[0].Above != 200_000 || p.Tiers[1].Above != 1_000_000 {
		t.Fatalf("tiers must be sorted ascending: %+v", p.Tiers)
	}
	if p.Tiers[1].Output != p.Output {
		t.Errorf("a tier without an output price inherits the base one, got %d", p.Tiers[1].Output)
	}
}

func TestMicroUSDRounds(t *testing.T) {
	if got := microUSD(0.0000015); got != 2 {
		t.Fatalf("got %d", got)
	}
}

func tier(size int, input, output *float64) RawTier {
	t := RawTier{Input: input, Output: output}
	t.Tier.Type, t.Tier.Size = "context", size
	return t
}
