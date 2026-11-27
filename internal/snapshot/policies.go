package snapshot

import (
	"errors"
	"fmt"

	"github.com/notshekhar/helm/internal/policy"
)

// namedPolicies indexes the named policies, checking each against the
// snapshot being built: a policy naming a model or upstream that isn't
// there would fail every request that uses it.
func namedPolicies(list []*policy.Policy, s *Snapshot) (map[string]*policy.Policy, error) {
	out := make(map[string]*policy.Policy, len(list))
	var errs []error
	for _, p := range list {
		if _, dup := out[p.Name]; dup {
			errs = append(errs, fmt.Errorf("policy %s is listed twice", p.Name))
			continue
		}
		out[p.Name] = p
		errs = append(errs, p.Validate(s.Catalog, s.upstreamIDs)) // its errors name the policy
	}
	return out, errors.Join(errs...)
}
