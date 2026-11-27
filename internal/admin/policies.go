package admin

import (
	"encoding/json/jsontext"

	"github.com/notshekhar/helm/internal/policy"
	router "github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/storage"
)

// Named policies: every save is a new version; rollback points the head
// at an earlier one. Nothing is ever overwritten.

func listPolicies(c *call) (any, error) {
	heads, err := c.deps.Policies.PolicyHeads(c.ctx)
	return orEmpty(heads), err
}

func getPolicy(c *call) (any, error) {
	head, err := c.head(c.r.PathValue("name"))
	if err == nil && head == nil {
		err = notFoundf("no policy %q", c.r.PathValue("name"))
	}
	return head, err
}

func policyVersions(c *call) (any, error) {
	all, err := c.deps.Policies.PolicyVersions(c.ctx, c.r.PathValue("name"))
	return orEmpty(all), err
}

func savePolicy(c *call) (any, error) {
	name := c.r.PathValue("name")
	c.target = "policy:" + name
	in, err := decode[struct {
		Policy jsontext.Value `json:"policy"`
		Note   string         `json:"note"`
	}](c)
	if err != nil {
		return nil, err
	}
	p, err := policy.Parse(in.Policy)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	if p.Name != name {
		return nil, badRequest("the policy's name is %q but the path says %q", p.Name, name)
	}
	if name == reservedPolicyName {
		return nil, badRequest("a named policy can't be called %q", reservedPolicyName)
	}
	if err := c.recordHead(name); err != nil {
		return nil, err
	}
	version, err := c.deps.Policies.SavePolicy(c.ctx, name, in.Policy, in.Note, c.p.AccountID)
	if err != nil {
		return nil, err
	}
	c.after = map[string]any{"version": version, "policy": in.Policy}
	return map[string]any{"name": name, "version": version}, nil
}

func rollbackPolicy(c *call) (any, error) {
	name := c.r.PathValue("name")
	c.target = "policy:" + name
	in, err := decode[struct {
		Version int64 `json:"version"`
	}](c)
	if err != nil {
		return nil, err
	}
	if err := c.recordHead(name); err != nil {
		return nil, err
	}
	if err := c.deps.Policies.SetPolicyHead(c.ctx, name, in.Version); err != nil {
		return nil, err
	}
	c.after = map[string]int64{"version": in.Version}
	return map[string]any{"name": name, "version": in.Version}, nil
}

// head is the version of name serving now, nil when there's none.
func (c *call) head(name string) (*storage.PolicyVersion, error) {
	heads, err := c.deps.Policies.PolicyHeads(c.ctx)
	for i := range heads {
		if heads[i].Name == name {
			return &heads[i], err
		}
	}
	return nil, err
}

// recordHead puts the version being replaced in the audit entry.
func (c *call) recordHead(name string) error {
	head, err := c.head(name)
	if head != nil {
		c.before = map[string]int64{"version": head.Version}
	}
	return err
}

// dryRun plans one request under a draft — sent in the body — or, with
// no draft, the policy as it serves now. It changes nothing.
func dryRun(c *call) (any, error) {
	in, err := decode[struct {
		Policy  jsontext.Value       `json:"policy,omitzero"`
		Request router.DryRunRequest `json:"request"`
	}](c)
	if err != nil {
		return nil, err
	}
	draft, err := c.draft(c.r.PathValue("name"), in.Policy)
	if err != nil {
		return nil, err
	}
	return c.deps.Router.DryRun(draft, in.Request)
}

func (c *call) draft(name string, body jsontext.Value) (*policy.Policy, error) {
	if len(body) > 0 {
		p, err := policy.Parse(body)
		if err != nil {
			return nil, badRequest("%v", err)
		}
		return p, nil
	}
	if p, ok := c.deps.Snapshots.Current().Policies[name]; ok {
		return p, nil
	}
	return nil, notFoundf("no policy %q; send a draft to dry-run", name)
}

// reservedPolicyName is taken by the inline-policy routes under
// /admin/policies/inline.
const reservedPolicyName = "inline"

func listInline(c *call) (any, error) {
	all, err := c.deps.Inline.ListInline(c.ctx)
	return orEmpty(all), err
}

// promoteInline saves an inline policy, as sent, as the next version of
// the named policy its own "name" field gives.
func promoteInline(c *call) (any, error) {
	hash := c.r.PathValue("hash")
	c.target = "inline:" + hash
	seen, err := c.deps.Inline.Inline(c.ctx, hash)
	if err != nil {
		return nil, err
	}
	p, err := policy.Parse(seen.Body)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	if p.Name == reservedPolicyName {
		return nil, badRequest("a named policy can't be called %q", reservedPolicyName)
	}
	if err := c.recordHead(p.Name); err != nil {
		return nil, err
	}
	version, err := c.deps.Policies.SavePolicy(c.ctx, p.Name, seen.Body, "promoted from inline "+hash, c.p.AccountID)
	if err != nil {
		return nil, err
	}
	c.after = map[string]any{"policy": p.Name, "version": version}
	return map[string]any{"name": p.Name, "version": version}, nil
}
