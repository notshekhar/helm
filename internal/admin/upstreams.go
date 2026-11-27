package admin

import (
	"slices"

	"github.com/notshekhar/helm/internal/upstream"
)

// Upstreams: the provider accounts helm routes to. Keys are set apart,
// on the credential route; here an upstream only names its key.

// upstreamBody is an upstream with its on/off switch, which the upstream
// type keeps out of JSON (it comes from the database, not seed files).
// NotReady says why an enabled one is skipped: most often, no key yet.
type upstreamBody struct {
	upstream.Upstream
	Enabled  bool   `json:"enabled"`
	NotReady string `json:"notReady,omitzero"`
}

func listUpstreams(c *call) (any, error) {
	all, err := c.deps.Upstreams.ListUpstreams(c.ctx)
	notReady := c.deps.Snapshots.Current().NotReady
	out := make([]upstreamBody, 0, len(all))
	for _, u := range all {
		out = append(out, upstreamBody{Upstream: u, Enabled: u.Enabled, NotReady: notReady[u.ID]})
	}
	return out, err
}

// putUpstream adds an upstream or replaces one.
func putUpstream(c *call) (any, error) {
	id := c.r.PathValue("id")
	c.target = "upstream:" + id
	in, err := decode[upstreamBody](c)
	if err != nil {
		return nil, err
	}
	in.ID, in.Upstream.Enabled = id, in.Enabled
	if err := in.Upstream.Validate(); err != nil {
		return nil, badRequest("%v", err)
	}
	if before, err := c.upstream(id); err != nil {
		return nil, err
	} else if before != nil {
		c.before = upstreamBody{Upstream: *before, Enabled: before.Enabled}
	}
	c.after = in
	return in, c.deps.Upstreams.PutUpstream(c.ctx, in.Upstream)
}

func toggleUpstream(c *call) (any, error) {
	id := c.r.PathValue("id")
	c.target = "upstream:" + id
	in, err := decode[struct {
		Enabled bool `json:"enabled"`
	}](c)
	if err != nil {
		return nil, err
	}
	c.after = map[string]bool{"enabled": in.Enabled}
	return map[string]any{"id": id, "enabled": in.Enabled}, c.deps.Upstreams.SetUpstreamEnabled(c.ctx, id, in.Enabled)
}

// testUpstream makes a one-token call with the upstream's own key, as
// configured now. It costs a fraction of a cent and changes nothing.
func testUpstream(c *call) (any, error) {
	id := c.r.PathValue("id")
	if _, ok := c.deps.Snapshots.Current().Upstreams[id]; !ok {
		return nil, notFoundf("no upstream %q", id)
	}
	if err := c.deps.TestUpstream(c.ctx, id); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil // the answer is the test's outcome, not a failed request
	}
	return map[string]any{"ok": true}, nil
}

// upstream is one upstream as the database has it, nil when there's none.
func (c *call) upstream(id string) (*upstream.Upstream, error) {
	all, err := c.deps.Upstreams.ListUpstreams(c.ctx)
	if i := slices.IndexFunc(all, func(u upstream.Upstream) bool { return u.ID == id }); i >= 0 {
		return &all[i], err
	}
	return nil, err
}
