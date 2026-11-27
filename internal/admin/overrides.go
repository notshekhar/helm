package admin

import (
	"github.com/notshekhar/helm/internal/catalog"
)

// Catalog overrides: fixes on top of models.dev, applied on the next
// snapshot. An edit that would break the config (a hidden model a policy
// pins) is refused like any other.

func listOverrides(c *call) (any, error) {
	all, err := c.deps.Overrides.ListOverrides(c.ctx)
	return orEmpty(all), err
}

func putOverride(c *call) (any, error) {
	key := c.r.PathValue("key")
	c.target = "override:" + key
	if err := catalog.CheckKey(key); err != nil {
		return nil, badRequest("%v", err)
	}
	in, err := decode[struct {
		Patch catalog.Override `json:"patch"`
		Note  string           `json:"note"`
	}](c)
	if err != nil {
		return nil, err
	}
	if c.before, err = c.override(key); err != nil {
		return nil, err
	}
	c.after = in.Patch
	return map[string]any{"key": key, "patch": in.Patch}, c.deps.Overrides.PutOverride(c.ctx, key, in.Patch, in.Note, c.p.AccountID)
}

func deleteOverride(c *call) (any, error) {
	key := c.r.PathValue("key")
	c.target = "override:" + key
	var err error
	if c.before, err = c.override(key); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, c.deps.Overrides.DeleteOverride(c.ctx, key)
}

// override is the patch at key now, nil when there's none, for the audit
// entry.
func (c *call) override(key string) (any, error) {
	all, err := c.deps.Overrides.ListOverrides(c.ctx)
	for _, o := range all {
		if o.Key == key {
			return o.Patch, err
		}
	}
	return nil, err
}
