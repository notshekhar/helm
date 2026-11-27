package policy

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

// maxTotal caps a request's total timeout.
const maxTotal = time.Hour

// Validate checks p against the catalog and upstreams it would route over.
// A policy is accepted whole or refused; never half-applied.
func (p *Policy) Validate(cat *catalog.Catalog, upstreams map[string]bool) error {
	var errs []error
	if p.Name == "" {
		errs = append(errs, errors.New("name is required"))
	}
	// An empty catalog means no upstream can be called yet (a fresh
	// install, no keys): there's nothing to check models against.
	if len(cat.Models()) > 0 {
		errs = append(errs, p.checkModels(cat)...)
		errs = append(errs, p.checkAliases(cat)...)
	}
	for i, d := range p.Deny {
		errs = append(errs, checkUpstreams(fmt.Sprintf("deny[%d]", i), d.Upstreams, upstreams)...)
	}
	errs = append(errs, p.checkSettings("defaults", p.Defaults.Retry, p.Defaults.Timeouts)...)
	for i := range p.Rules {
		errs = append(errs, p.checkRule(&p.Rules[i], upstreams)...)
	}
	if err := errors.Join(errs...); err != nil {
		return invalid("%s: %v", p.label(), err)
	}
	return nil
}

func (p *Policy) label() string {
	if p.Name == "" {
		return "policy"
	}
	return "policy " + p.Name
}

// checkModels: every glob must match something, and every exact model must
// keep at least one endpoint after the denies.
func (p *Policy) checkModels(cat *catalog.Catalog) []error {
	if len(p.Models) == 0 {
		return []error{errors.New("models is empty: the policy would serve nothing")}
	}
	everyone := caller.Ceiling{Upstreams: []string{"*"}, Models: []string{"*"}}
	var errs []error
	for _, pattern := range p.Models {
		if !slices.ContainsFunc(cat.Models(), func(m catalog.ModelID) bool { return match.Glob(pattern, string(m)) }) {
			errs = append(errs, fmt.Errorf("models: %q matches no model", pattern))
			continue
		}
		if match.IsGlob(pattern) {
			continue
		}
		kept, _ := p.endpoints(cat.Endpoints(catalog.ModelID(pattern)), everyone, nil, Request{Kind: catalog.KindLanguage})
		if len(kept) == 0 {
			errs = append(errs, fmt.Errorf("models: %s has no endpoint left after deny", pattern))
		}
	}
	return errs
}

func (p *Policy) checkAliases(cat *catalog.Catalog) []error {
	var errs []error
	for name, targets := range p.Aliases {
		if _, isModel := cat.Resolve(name); isModel {
			errs = append(errs, fmt.Errorf("alias %q is also a model id", name))
		}
		if len(targets) == 0 {
			errs = append(errs, fmt.Errorf("alias %q lists no models", name))
		}
		for _, t := range targets {
			id, ok := cat.Resolve(t)
			if !ok || !match.Any(p.Models, string(id)) {
				errs = append(errs, fmt.Errorf("alias %q: %s is not a model this policy serves", name, t))
			}
		}
	}
	return errs
}

func (p *Policy) checkRule(r *Rule, upstreams map[string]bool) []error {
	where := "rule " + r.Name
	var errs []error
	if r.Name == "" {
		errs = append(errs, errors.New("every rule needs a name"))
	}
	if _, ok := strategies[r.Strategy]; !ok {
		errs = append(errs, fmt.Errorf("%s: unknown strategy %q", where, r.Strategy))
	}
	errs = append(errs, checkWeights(where, r, upstreams)...)
	if r.Sticky != "" && r.Sticky != "none" && r.Sticky != "conversation" {
		errs = append(errs, fmt.Errorf("%s: sticky must be conversation or none", where))
	}
	for _, n := range r.Match.Needs {
		if !slices.Contains(needNames, n) {
			errs = append(errs, fmt.Errorf("%s: unknown need %q", where, n))
		}
	}
	errs = append(errs, checkUpstreams(where, slices.DeleteFunc(slices.Clone(r.Endpoints), func(s string) bool { return s == "*" }), upstreams)...)
	return append(errs, p.checkSettings(where, r.Retry, r.Timeouts)...)
}

func checkWeights(where string, r *Rule, upstreams map[string]bool) []error {
	if r.Strategy != "weighted" {
		if len(r.Weights) > 0 {
			return []error{fmt.Errorf("%s: weights only apply to the weighted strategy", where)}
		}
		return nil
	}
	if len(r.Weights) == 0 {
		return []error{fmt.Errorf("%s: weighted needs weights", where)}
	}
	var errs []error
	for up, w := range r.Weights {
		if w <= 0 {
			errs = append(errs, fmt.Errorf("%s: weight for %s must be above 0", where, up))
		}
		if !upstreams[up] {
			errs = append(errs, fmt.Errorf("%s: no upstream %q", where, up))
		}
	}
	return errs
}

func checkUpstreams(where string, names []string, upstreams map[string]bool) []error {
	var errs []error
	for _, u := range names {
		if !upstreams[u] && !match.IsGlob(u) {
			errs = append(errs, fmt.Errorf("%s: no upstream %q", where, u))
		}
	}
	return errs
}

func (p *Policy) checkSettings(where string, r *Retry, t *Timeouts) []error {
	var errs []error
	if r != nil {
		if r.MaxAttempts < 1 || r.MaxAttempts > 6 {
			errs = append(errs, fmt.Errorf("%s: retry.maxAttempts must be 1 to 6", where))
		}
		for _, c := range r.On {
			if !slices.Contains(retryableClasses, c) {
				errs = append(errs, fmt.Errorf("%s: can't retry on %q", where, c))
			}
		}
	}
	if t != nil {
		total := time.Duration(t.Total)
		if total > maxTotal || t.FirstToken < 0 || t.Idle < 0 || total < 0 {
			errs = append(errs, fmt.Errorf("%s: timeouts must be positive, total at most 1h", where))
		}
		if total > 0 && time.Duration(t.FirstToken) > total {
			errs = append(errs, fmt.Errorf("%s: firstToken is longer than total", where))
		}
	}
	return errs
}
