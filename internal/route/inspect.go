package route

import (
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
)

// What the dashboard may see of the router: live endpoint state, and
// where a request would go under a draft policy.

// EndpointHealth is one endpoint's live state.
type EndpointHealth struct {
	Endpoint string          `json:"endpoint"`
	Upstream string          `json:"upstream"`
	Model    catalog.ModelID `json:"model"`
	State    string          `json:"state"`           // healthy | cooling_down | open | half_open
	Until    time.Time       `json:"until,omitzero"`  // cooling down until
	TTFTms   int64           `json:"ttftMs,omitzero"` // time to first token, moving average
}

// Health lists every endpoint in the current catalog.
func (r *Router) Health() []EndpointHealth {
	cat := r.Snapshots.Current().Catalog
	var out []EndpointHealth
	for _, m := range cat.Models() {
		for _, ep := range cat.Endpoints(m) {
			out = append(out, r.endpointHealth(ep))
		}
	}
	return out
}

func (r *Router) endpointHealth(ep catalog.Endpoint) EndpointHealth {
	state, until := r.health.State(ep.ID())
	h := EndpointHealth{Endpoint: ep.ID(), Upstream: ep.Upstream, Model: ep.Model, State: state.String(), Until: until}
	if ttft, ok := r.health.TTFT(ep.ID()); ok {
		h.TTFTms = ttft.Milliseconds()
	}
	return h
}

// ResetHealth brings an endpoint back into rotation now.
func (r *Router) ResetHealth(endpoint string) { r.health.Reset(endpoint) }

// DryRunRequest is the request a dry run plans for.
type DryRunRequest struct {
	Caller      caller.ID `json:"caller"`
	Tenant      string    `json:"tenant"`
	Model       string    `json:"model"`
	Tools       bool      `json:"tools,omitzero"`
	Images      bool      `json:"images,omitzero"`
	Reasoning   string    `json:"reasoning,omitzero"`
	InputTokens int       `json:"inputTokens,omitzero"`
}

// DryRun is where the request would go: candidates in the order they'd
// be tried, each with its state now, and why every other endpoint can't.
type DryRun struct {
	Rule       string           `json:"rule"`
	Candidates []DryCandidate   `json:"candidates"`
	Dropped    []policy.Dropped `json:"dropped"`
}

type DryCandidate struct {
	EndpointHealth
	UpstreamModel string           `json:"upstreamModel"`
	InputPrice    catalog.MicroUSD `json:"inputPrice"` // per million tokens
	OutputPrice   catalog.MicroUSD `json:"outputPrice"`
}

// DryRun plans req under draft — a policy not yet saved — against the
// current snapshot and the caller's ceiling. It calls nobody.
func (r *Router) DryRun(draft *policy.Policy, req DryRunRequest) (DryRun, error) {
	snap := r.Snapshots.Current()
	ceiling, ok := snap.Ceilings[req.Caller]
	if !ok {
		return DryRun{}, fail(ClassPolicyForbidden, "caller %s has no ceiling", req.Caller)
	}
	if err := draft.Validate(snap.Catalog, snap.UpstreamIDs()); err != nil {
		return DryRun{}, fail(ClassInvalidPolicy, "%v", err)
	}
	plan, err := draft.Plan(snap.Catalog, ceiling, policy.Request{
		Model: req.Model, Tenant: req.Tenant, Kind: catalog.KindLanguage, Stats: stats{r},
		Needs: policy.Needs{Tools: req.Tools, Images: req.Images, Reasoning: req.Reasoning, InputTokens: req.InputTokens},
	})
	if err != nil {
		return DryRun{}, planError(err)
	}
	out := DryRun{Rule: plan.Rule, Candidates: []DryCandidate{}, Dropped: plan.Dropped}
	for _, ep := range plan.Candidates {
		out.Candidates = append(out.Candidates, DryCandidate{EndpointHealth: r.endpointHealth(ep), UpstreamModel: ep.UpstreamModel,
			InputPrice: ep.Price.Input, OutputPrice: ep.Price.Output})
	}
	if out.Dropped == nil {
		out.Dropped = []policy.Dropped{}
	}
	return out, nil
}
