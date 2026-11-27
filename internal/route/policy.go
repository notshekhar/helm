package route

import (
	"errors"
	"slices"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
)

// policyFor finds the policy a call names, enforcing who may use what.
func (r *Router) policyFor(call Call, ceiling caller.Ceiling, snap *snapshot.Snapshot) (*policy.Policy, error) {
	switch {
	case call.PolicyName != "" && call.PolicyHash != "":
		return nil, fail(ClassInvalidRequest, "send x-helm-policy or x-helm-policy-hash, not both")
	case call.PolicyName != "":
		return named(call, snap)
	case call.PolicyHash != "":
		return r.inlinePolicy(call, ceiling, snap)
	}
	return nil, fail(ClassInvalidRequest, "x-helm-policy or x-helm-policy-hash is required")
}

func named(call Call, snap *snapshot.Snapshot) (*policy.Policy, error) {
	p, ok := snap.Policies[call.PolicyName]
	if !ok {
		return nil, fail(ClassUnknownPolicy, "no policy %q", call.PolicyName)
	}
	if len(p.Callers) > 0 && !slices.Contains(p.Callers, string(call.Caller)) {
		return nil, fail(ClassPolicyForbidden, "caller %s may not use policy %s", call.Caller, p.Name)
	}
	return p, nil
}

func (r *Router) inlinePolicy(call Call, ceiling caller.Ceiling, snap *snapshot.Snapshot) (*policy.Policy, error) {
	if !ceiling.InlinePolicies {
		return nil, fail(ClassInlineForbidden, "caller %s may only use named policies", call.Caller)
	}
	p, fresh, err := r.inline.Get(call.PolicyHash, call.PolicyBody, snap.Version, func(p *policy.Policy) error {
		return p.Validate(snap.Catalog, snap.UpstreamIDs())
	})
	switch {
	case errors.Is(err, policy.ErrHashUnknown):
		return nil, fail(ClassPolicyHash, "%v", err)
	case errors.Is(err, policy.ErrInvalid):
		return nil, fail(ClassInvalidPolicy, "%v", err)
	case err != nil:
		return nil, err
	case fresh:
		r.Inline.Seen(call.PolicyHash, string(call.Caller), p.Name, call.PolicyBody)
	default:
		r.Inline.Touch(call.PolicyHash)
	}
	return p, nil
}

// InlineSink hears of every inline policy used; *seen.Recorder in
// production. Both calls return at once.
type InlineSink interface {
	Seen(hash, caller, label string, body []byte) // checked from its body just now
	Touch(hash string)                            // used again
}

type noInline struct{}

func (noInline) Seen(string, string, string, []byte) {}
func (noInline) Touch(string)                        {}
