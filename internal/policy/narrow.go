package policy

import (
	"cmp"
	"slices"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

// Narrowing is a request's own routing knobs — the native body's `route`,
// OpenRouter's `provider` object. It can only remove or reorder endpoints
// the policy already allows, never add one (policies.md#request-narrowing).
type Narrowing struct {
	Only     []string        `json:"only,omitempty"`   // upstream ids to keep
	Ignore   []string        `json:"ignore,omitempty"` // upstream ids to drop
	Order    []string        `json:"order,omitempty"`  // upstream ids to try first, in this order
	Sort     string          `json:"sort,omitempty"`   // "price": cheapest first
	MaxPrice *match.PriceCap `json:"maxPrice,omitempty"`
}

// apply narrows eps, saying why each removed endpoint went.
func (n *Narrowing) apply(eps []catalog.Endpoint, needs Needs) (kept []catalog.Endpoint, dropped []Dropped) {
	if n == nil {
		return eps, nil
	}
	for _, ep := range eps {
		switch {
		case len(n.Only) > 0 && !slices.Contains(n.Only, ep.Upstream):
			dropped = append(dropped, Dropped{Endpoint: ep.ID(), By: "route.only"})
		case slices.Contains(n.Ignore, ep.Upstream):
			dropped = append(dropped, Dropped{Endpoint: ep.ID(), By: "route.ignore"})
		case !n.MaxPrice.Allows(ep.Price):
			dropped = append(dropped, Dropped{Endpoint: ep.ID(), By: "route.maxPrice"})
		default:
			kept = append(kept, ep)
		}
	}
	if n.Sort == "price" {
		byEstimate(kept, needs)
	}
	if len(n.Order) > 0 {
		kept, _ = orderByUpstream(kept, append(slices.Clone(n.Order), "*"))
	}
	return kept, dropped
}

// sorts a request may ask for.
var narrowSorts = []string{"", "price"}

// estimate is roughly what this request would cost on ep, in
// micro-dollar-tokens; only the order it gives matters.
func estimate(ep catalog.Endpoint, needs Needs) int64 {
	return int64(needs.InputTokens)*int64(ep.Price.Input) + int64(needs.output())*int64(ep.Price.Output)
}

// byEstimate sorts cheapest first, keeping the existing order among ties.
func byEstimate(eps []catalog.Endpoint, needs Needs) {
	slices.SortStableFunc(eps, func(a, b catalog.Endpoint) int {
		return cmp.Compare(estimate(a, needs), estimate(b, needs))
	})
}
