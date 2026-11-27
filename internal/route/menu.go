package route

import (
	"maps"
	"slices"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/health"
)

// Listing is one model on a product's menu.
type Listing struct {
	catalog.Offer
	// Available is false while every endpoint is down, so a product can
	// grey the model out instead of sending a request that will 503.
	Available bool
}

// Menu lists what the call's policy serves its tenant, sorted by id.
// Only Model, Caller, Tenant and the policy fields of call are read.
func (r *Router) Menu(call Call) ([]Listing, error) {
	snap := r.Snapshots.Current()
	ceiling, pol, err := r.admit(call, snap)
	if err != nil {
		return nil, err
	}
	menu := pol.Menu(snap.Catalog, ceiling, call.Tenant)
	out := make([]Listing, 0, len(menu))
	for _, m := range slices.Sorted(maps.Keys(menu)) {
		eps := menu[m]
		out = append(out, Listing{Offer: catalog.Merge(eps), Available: r.anyUp(eps)})
	}
	return out, nil
}

func (r *Router) anyUp(eps []catalog.Endpoint) bool {
	return slices.ContainsFunc(eps, func(ep catalog.Endpoint) bool {
		state, _ := r.health.State(ep.ID())
		return state == health.Healthy || state == health.HalfOpen
	})
}
