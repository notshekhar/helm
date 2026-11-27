package admin

import (
	"slices"
	"strconv"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/storage"
)

// Callers: our backends, the most each may use, and their secrets. A
// secret is shown once, when it's made; helm keeps only its hash.

func listCallers(c *call) (any, error) {
	all, err := c.deps.Callers.ListCallers(c.ctx)
	return orEmpty(all), err
}

// putCaller creates a caller or replaces its ceiling.
func putCaller(c *call) (any, error) {
	id := caller.ID(c.r.PathValue("id"))
	c.target = "caller:" + string(id)
	in, err := decode[struct {
		Ceiling caller.Ceiling `json:"ceiling"`
	}](c)
	if err != nil {
		return nil, err
	}
	if before, err := c.callerInfo(id); err != nil {
		return nil, err
	} else if before != nil {
		c.before = before.Ceiling
	}
	if err := c.deps.Callers.PutCeiling(c.ctx, id, in.Ceiling); err != nil {
		return nil, err
	}
	c.after = in.Ceiling
	return map[string]any{"id": id, "ceiling": in.Ceiling}, nil
}

func addCallerSecret(c *call) (any, error) {
	id := caller.ID(c.r.PathValue("id"))
	c.target = "caller:" + string(id)
	secret, hashHex, err := caller.NewSecret()
	if err != nil {
		return nil, err
	}
	hash, err := caller.ParseHash(hashHex)
	if err != nil {
		return nil, err
	}
	n, err := c.deps.Callers.AddCallerSecret(c.ctx, id, hash)
	if err != nil {
		return nil, err
	}
	c.after = map[string]int{"n": n}
	return map[string]any{"caller": id, "n": n, "secret": secret}, nil
}

func removeCallerSecret(c *call) (any, error) {
	id := caller.ID(c.r.PathValue("id"))
	c.target = "caller:" + string(id)
	n, err := strconv.Atoi(c.r.PathValue("n"))
	if err != nil {
		return nil, badRequest("the secret slot is 1 or 2")
	}
	c.before = map[string]int{"n": n}
	return map[string]bool{"ok": true}, c.deps.Callers.RemoveCallerSecret(c.ctx, id, n)
}

// callerInfo is one caller, nil when there's no such caller.
func (c *call) callerInfo(id caller.ID) (*storage.CallerInfo, error) {
	all, err := c.deps.Callers.ListCallers(c.ctx)
	if i := slices.IndexFunc(all, func(ci storage.CallerInfo) bool { return ci.ID == id }); i >= 0 {
		return &all[i], err
	}
	return nil, err
}
