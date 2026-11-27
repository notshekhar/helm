package route

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/health"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
)

// prepared is a call with everything decided except which endpoint
// answers.
type prepared struct {
	call       Call
	policy     string             // the policy's name (an inline one's label), for usage
	snap       *snapshot.Snapshot // one snapshot for every attempt
	settings   policy.Settings
	candidates []catalog.Endpoint
	stickyKey  string // "" = not sticky
	tokens     int    // estimate, for upstream token budgets
	streaming  bool   // time to first token is measured only on streams
}

// prepare checks who's asking, finds the policy, and orders the endpoints
// that may serve.
func (r *Router) prepare(call Call) (*prepared, error) {
	snap := r.Snapshots.Current()
	ceiling, pol, err := r.admit(call, snap)
	if err != nil {
		return nil, err
	}
	needs := policy.NeedsOf(call.Options)
	plan, err := pol.Plan(snap.Catalog, ceiling, policy.Request{
		Model: call.Model, Tenant: call.Tenant, Kind: catalog.KindLanguage, Needs: needs, Narrow: call.Narrow,
		Stats: stats{r},
	})
	if err != nil {
		return nil, planError(err)
	}
	p := &prepared{call: call, policy: pol.Name, snap: snap, settings: plan.Settings, tokens: needs.Tokens()}
	if plan.Settings.Sticky && call.Conversation != "" {
		p.stickyKey = call.Conversation
	}
	var down []policy.Dropped
	p.candidates, down = r.order(plan.Candidates, p.stickyKey)
	if len(p.candidates) == 0 {
		return nil, fail(ClassNoEndpoint, "no endpoint can serve %s: %s", call.Model, reasons(append(plan.Dropped, down...)))
	}
	return p, nil
}

// admit checks who's asking and for which tenant, and finds the policy
// they may use. Every call and model listing goes through it.
func (r *Router) admit(call Call, snap *snapshot.Snapshot) (caller.Ceiling, *policy.Policy, error) {
	ceiling, ok := snap.Ceilings[call.Caller]
	if !ok {
		return caller.Ceiling{}, nil, fail(ClassPolicyForbidden, "caller %s has no ceiling", call.Caller)
	}
	if call.Tenant == "" {
		return caller.Ceiling{}, nil, fail(ClassInvalidRequest, "x-helm-tenant is required")
	}
	if !ceiling.AllowsTenant(call.Tenant) {
		return caller.Ceiling{}, nil, fail(ClassTenantForbidden, "caller %s may not send tenant %q", call.Caller, call.Tenant)
	}
	pol, err := r.policyFor(call, ceiling, snap)
	return ceiling, pol, err
}

func planError(err error) error {
	switch {
	case errors.Is(err, policy.ErrUnknownModel):
		return fail(ClassUnknownModel, "%v", err)
	case errors.Is(err, policy.ErrModelNotInPolicy):
		return fail(ClassModelNotInPolicy, "%v", err)
	case errors.Is(err, policy.ErrNoNarrowing), errors.Is(err, policy.ErrBadNarrowing):
		return fail(ClassInvalidRequest, "%v", err)
	}
	return err
}

// order applies health — open circuits and cooldowns leave the list, but
// never reorder it — then puts the conversation's last endpoint first.
// When only cooling-down endpoints are left, the one free soonest stays:
// better a likely 429 than a certain 503.
func (r *Router) order(eps []catalog.Endpoint, stickyKey string) ([]catalog.Endpoint, []policy.Dropped) {
	var kept []catalog.Endpoint
	var down []policy.Dropped
	var soonest *catalog.Endpoint
	var soonestAt time.Time
	for _, ep := range eps {
		state, until := r.health.State(ep.ID())
		switch state {
		case health.Healthy, health.HalfOpen:
			kept = append(kept, ep)
			continue
		case health.CoolingDown:
			if soonest == nil || until.Before(soonestAt) {
				soonest, soonestAt = &ep, until
			}
			down = append(down, policy.Dropped{Endpoint: ep.ID(), By: "cooling down"})
		case health.Open:
			down = append(down, policy.Dropped{Endpoint: ep.ID(), By: "circuit open"})
		}
	}
	if len(kept) == 0 && soonest != nil {
		kept = []catalog.Endpoint{*soonest}
	}
	return r.stickyFirst(kept, stickyKey), down
}

func (r *Router) stickyFirst(eps []catalog.Endpoint, key string) []catalog.Endpoint {
	if key == "" {
		return eps
	}
	last, ok := r.sticky.Get(key)
	if !ok {
		return eps
	}
	for i, ep := range eps {
		if ep.ID() == last {
			return append([]catalog.Endpoint{ep}, append(eps[:i:i], eps[i+1:]...)...)
		}
	}
	return eps
}

func reasons(dropped []policy.Dropped) string {
	if len(dropped) == 0 {
		return "the catalog lists none"
	}
	parts := make([]string, 0, len(dropped))
	for _, d := range dropped {
		parts = append(parts, fmt.Sprintf("%s (%s)", d.Endpoint, d.By))
	}
	return strings.Join(parts, ", ")
}
