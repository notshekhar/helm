package policy

import (
	"errors"
	"fmt"
	"slices"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

// Request is what a plan is made for.
type Request struct {
	Model  string // as sent: public id, legacy id or alias
	Tenant string
	Kind   catalog.Kind
	Needs  Needs
	Narrow *Narrowing // the request's own route; nil = none
	Stats  Stats      // live numbers for weighted/fastest/least-used; nil = rule order
}

// Plan is the ordered endpoints a request may try, and how.
type Plan struct {
	Rule       string // name of the rule that decided; "" = the implicit catch-all
	Settings   Settings
	Candidates []catalog.Endpoint
	Dropped    []Dropped // why the others can't serve; for no_endpoint errors and dry runs
}

// Dropped is an endpoint left out, and what left it out.
type Dropped struct {
	Endpoint string `json:"endpoint"`
	By       string `json:"by"` // "ceiling", "deny[0]", "needs:tools", "rule:claude", "maxPrice"
}

var (
	ErrUnknownModel     = errors.New("unknown model")
	ErrModelNotInPolicy = errors.New("model not in policy")
	ErrNoNarrowing      = errors.New("this policy doesn't let requests narrow routing")
	ErrBadNarrowing     = errors.New("route.sort must be \"price\"")
)

// Plan works out where req may go: models → policy and ceiling gate → the
// matching rule → filters → order. Health and stickiness are the caller's
// to apply after, since they change by the second and plans don't.
func (p *Policy) Plan(cat *catalog.Catalog, ceiling caller.Ceiling, req Request) (Plan, error) {
	if err := p.checkNarrowing(req.Narrow); err != nil {
		return Plan{}, err
	}
	models, err := p.models(cat, ceiling, req.Model)
	if err != nil {
		return Plan{}, err
	}
	var plan Plan
	for i, m := range models {
		rule := p.rule(req, m)
		if i == 0 { // one request, one set of settings: the first model's rule
			plan.Settings = p.settings(rule)
			if rule != nil {
				plan.Rule = rule.Name
			}
		}
		kept, dropped := p.endpoints(cat.Endpoints(m), ceiling, rule, req)
		kept, narrowed := req.Narrow.apply(kept, req.Needs)
		plan.Candidates = append(plan.Candidates, kept...)
		plan.Dropped = append(plan.Dropped, append(dropped, narrowed...)...)
	}
	return plan, nil
}

func (p *Policy) checkNarrowing(n *Narrowing) error {
	switch {
	case n == nil:
		return nil
	case !p.Defaults.Narrowing:
		return ErrNoNarrowing
	case !slices.Contains(narrowSorts, n.Sort):
		return ErrBadNarrowing
	}
	return nil
}

// models resolves what was asked for into public models the policy and
// the ceiling both serve. An alias lists several; only it may switch model.
func (p *Policy) models(cat *catalog.Catalog, ceiling caller.Ceiling, asked string) ([]catalog.ModelID, error) {
	var ids []catalog.ModelID
	if targets, isAlias := p.Aliases[asked]; isAlias {
		for _, t := range targets {
			if id, ok := cat.Resolve(t); ok {
				ids = append(ids, id)
			}
		}
	} else {
		id, ok := cat.Resolve(asked)
		if !ok {
			return nil, fmt.Errorf("%w %q", ErrUnknownModel, asked)
		}
		ids = []catalog.ModelID{id}
	}
	served := slices.DeleteFunc(ids, func(m catalog.ModelID) bool {
		return !match.Any(p.Models, string(m)) || !ceiling.AllowsModel(m)
	})
	if len(served) == 0 {
		// Same answer for "the policy doesn't serve it" and "the ceiling
		// forbids it": a caller can't probe what others may use.
		return nil, fmt.Errorf("%w: %s", ErrModelNotInPolicy, asked)
	}
	return served, nil
}

// rule is the first rule matching req for model m; nil = catch-all.
func (p *Policy) rule(req Request, m catalog.ModelID) *Rule {
	for i := range p.Rules {
		if p.Rules[i].Match.fits(req, m) {
			return &p.Rules[i]
		}
	}
	return nil
}

func (mt Match) fits(req Request, m catalog.ModelID) bool {
	if mt.Model != "" && !match.Glob(mt.Model, req.Model) && !match.Glob(mt.Model, string(m)) {
		return false
	}
	if mt.Tenant != "" && !match.Glob(mt.Tenant, req.Tenant) {
		return false
	}
	if mt.MinContext > 0 && req.Needs.InputTokens < mt.MinContext {
		return false
	}
	for _, need := range mt.Needs {
		if !req.Needs.has(need) {
			return false
		}
	}
	return true
}

// endpoints filters one model's endpoints and puts them in the rule's order.
func (p *Policy) endpoints(all []catalog.Endpoint, ceiling caller.Ceiling, rule *Rule, req Request) (kept []catalog.Endpoint, dropped []Dropped) {
	for _, ep := range all {
		if by := p.dropReason(ep, ceiling, rule, req); by != "" {
			dropped = append(dropped, Dropped{Endpoint: ep.ID(), By: by})
			continue
		}
		kept = append(kept, ep)
	}
	if rule != nil && len(rule.Endpoints) > 0 {
		var unlisted []catalog.Endpoint
		kept, unlisted = orderByUpstream(kept, rule.Endpoints)
		for _, ep := range unlisted {
			dropped = append(dropped, Dropped{Endpoint: ep.ID(), By: "rule:" + rule.Name})
		}
	}
	return p.order(kept, rule, req), dropped
}

// dropReason says why ep can't serve req, or "" if it can. The ceiling is
// checked first and always.
func (p *Policy) dropReason(ep catalog.Endpoint, ceiling caller.Ceiling, rule *Rule, req Request) string {
	if ep.Kind != req.Kind {
		return "kind"
	}
	if !ceiling.AllowsEndpoint(ep) {
		return "ceiling"
	}
	for i, d := range p.Deny {
		if d.drops(ep, req.Tenant) {
			return fmt.Sprintf("deny[%d]", i)
		}
	}
	if need := req.Needs.unmet(ep); need != "" {
		return "needs:" + need
	}
	if rule != nil && !rule.MaxPrice.Allows(ep.Price) {
		return "maxPrice"
	}
	return ""
}

func (d Deny) drops(ep catalog.Endpoint, tenant string) bool {
	if d.Tenant != "" && !match.Glob(d.Tenant, tenant) {
		return false
	}
	set := false
	for _, f := range []struct {
		patterns []string
		value    string
	}{{d.Upstreams, ep.Upstream}, {d.Models, string(ep.Model)}, {d.Endpoints, ep.ID()}} {
		if len(f.patterns) == 0 {
			continue
		}
		set = true
		if !match.Any(f.patterns, f.value) {
			return false
		}
	}
	return set
}

// orderByUpstream puts endpoints in the order their upstreams are listed;
// "*" places every unlisted upstream there, in catalog order. Without "*",
// unlisted upstreams are returned separately.
func orderByUpstream(eps []catalog.Endpoint, order []string) (ordered, unlisted []catalog.Endpoint) {
	listed := func(ep catalog.Endpoint) bool { return slices.Contains(order, ep.Upstream) }
	for _, name := range order {
		for _, ep := range eps {
			if name == "*" && !listed(ep) || ep.Upstream == name {
				ordered = append(ordered, ep)
			}
		}
	}
	if slices.Contains(order, "*") {
		return ordered, nil
	}
	for _, ep := range eps {
		if !listed(ep) {
			unlisted = append(unlisted, ep)
		}
	}
	return ordered, unlisted
}
