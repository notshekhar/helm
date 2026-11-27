package policy

import (
	"cmp"
	"slices"
	"time"

	"github.com/notshekhar/helm/internal/catalog"
)

// Stats is what the live strategies read about endpoints right now; the
// router provides it. Kept small so plans stay testable with a fake.
type Stats interface {
	// TTFT is an endpoint's recent time to first token; false when there's
	// no recent measurement.
	TTFT(endpoint string) (time.Duration, bool)
	// Load is an upstream's requests in flight, relative to its limit.
	Load(upstream string) float64
	// Rand is a number in [0, 1), for weighted picks.
	Rand() float64
}

// strategy orders the endpoints a rule kept.
type strategy func(eps []catalog.Endpoint, rule *Rule, req Request) []catalog.Endpoint

var strategies = map[string]strategy{
	"":           priority,
	"priority":   priority,
	"weighted":   weighted,
	"cheapest":   cheapest,
	"fastest":    fastest,
	"least-used": leastUsed,
}

// liveStrategies need Stats; without them they keep the rule's order.
var liveStrategies = []string{"weighted", "fastest", "least-used"}

func (p *Policy) order(eps []catalog.Endpoint, rule *Rule, req Request) []catalog.Endpoint {
	if rule == nil {
		return eps
	}
	if req.Stats == nil && slices.Contains(liveStrategies, rule.Strategy) {
		return eps
	}
	return strategies[rule.Strategy](eps, rule, req)
}

// priority keeps the rule's order.
func priority(eps []catalog.Endpoint, _ *Rule, _ Request) []catalog.Endpoint { return eps }

// cheapest orders by what this request would cost.
func cheapest(eps []catalog.Endpoint, _ *Rule, req Request) []catalog.Endpoint {
	byEstimate(eps, req.Needs)
	return eps
}

// weighted draws endpoints at random by their upstream's weight, then puts
// any unweighted ones after, in the rule's order — spreading load across
// two keys while keeping a fallback.
func weighted(eps []catalog.Endpoint, rule *Rule, req Request) []catalog.Endpoint {
	var pool, rest []catalog.Endpoint
	for _, ep := range eps {
		if rule.Weights[ep.Upstream] > 0 {
			pool = append(pool, ep)
		} else {
			rest = append(rest, ep)
		}
	}
	var out []catalog.Endpoint
	for len(pool) > 0 {
		i := drawByWeight(pool, rule.Weights, req.Stats.Rand())
		out = append(out, pool[i])
		pool = slices.Delete(pool, i, i+1)
	}
	return append(out, rest...)
}

func drawByWeight(pool []catalog.Endpoint, weights map[string]int, r float64) int {
	total := 0
	for _, ep := range pool {
		total += weights[ep.Upstream]
	}
	target := r * float64(total)
	for i, ep := range pool {
		target -= float64(weights[ep.Upstream])
		if target < 0 {
			return i
		}
	}
	return len(pool) - 1
}

// fastest orders by recent time to first token. Endpoints with no recent
// measurement go first, so each gets probed and earns a number.
func fastest(eps []catalog.Endpoint, _ *Rule, req Request) []catalog.Endpoint {
	key := func(ep catalog.Endpoint) time.Duration {
		d, known := req.Stats.TTFT(ep.ID())
		if !known {
			return -1
		}
		return d
	}
	slices.SortStableFunc(eps, func(a, b catalog.Endpoint) int { return cmp.Compare(key(a), key(b)) })
	return eps
}

// leastUsed orders by how busy each upstream is against its limit.
func leastUsed(eps []catalog.Endpoint, _ *Rule, req Request) []catalog.Endpoint {
	slices.SortStableFunc(eps, func(a, b catalog.Endpoint) int {
		return cmp.Compare(req.Stats.Load(a.Upstream), req.Stats.Load(b.Upstream))
	})
	return eps
}
