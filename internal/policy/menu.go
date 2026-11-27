package policy

import (
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

// Menu lists every model the policy serves this tenant, each with the
// endpoints some request could reach, in the order a plain request tries
// them. Models no endpoint is left for are left out.
func (p *Policy) Menu(cat *catalog.Catalog, ceiling caller.Ceiling, tenant string) map[catalog.ModelID][]catalog.Endpoint {
	menu := map[catalog.ModelID][]catalog.Endpoint{}
	for _, m := range cat.Models() {
		if !match.Any(p.Models, string(m)) || !ceiling.AllowsModel(m) {
			continue
		}
		if eps := p.reachable(cat.Endpoints(m), ceiling, tenant, m); len(eps) > 0 {
			menu[m] = eps
		}
	}
	return menu
}

// reachable walks the rules a request for m could hit. A rule that
// depends on what's in the request (needs, context size) may or may not
// apply, so its endpoints count and the walk goes on; the first rule that
// always applies ends it, as it would in Plan.
func (p *Policy) reachable(all []catalog.Endpoint, ceiling caller.Ceiling, tenant string, m catalog.ModelID) []catalog.Endpoint {
	req := Request{Model: string(m), Tenant: tenant, Kind: all[0].Kind}
	var out []catalog.Endpoint
	seen := map[string]bool{}
	add := func(rule *Rule) {
		kept, _ := p.endpoints(all, ceiling, rule, req)
		for _, ep := range kept {
			if !seen[ep.ID()] {
				seen[ep.ID()] = true
				out = append(out, ep)
			}
		}
	}
	for i := range p.Rules {
		rule := &p.Rules[i]
		if !rule.Match.mayFit(req, m) {
			continue
		}
		add(rule)
		if rule.Match.unconditional() {
			return out
		}
	}
	add(nil) // the implicit catch-all
	return out
}

// mayFit is fits without the parts that depend on a request's content.
func (mt Match) mayFit(req Request, m catalog.ModelID) bool {
	loose := mt
	loose.Needs, loose.MinContext = nil, 0
	return loose.fits(req, m)
}

func (mt Match) unconditional() bool {
	return len(mt.Needs) == 0 && mt.MinContext == 0
}
