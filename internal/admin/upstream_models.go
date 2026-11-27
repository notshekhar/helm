package admin

import (
	"slices"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/upstream"
)

// An upstream's explicit models: the ones models.dev doesn't list for it
// (prox, ollama). A row that would break the config is refused like any
// other edit.

func listUpstreamModels(c *call) (any, error) {
	all, err := c.deps.Upstreams.UpstreamModels(c.ctx)
	return orEmpty(all[c.r.PathValue("id")]), err
}

func putUpstreamModel(c *call) (any, error) {
	id, model := c.r.PathValue("id"), catalog.ModelID(c.r.PathValue("model"))
	c.target = "upstream:" + id + "/" + string(model)
	up, err := c.knownUpstream(id)
	if err != nil {
		return nil, err
	}
	in, err := decode[catalog.Explicit](c)
	if err != nil {
		return nil, err
	}
	in.Model = model
	if err := in.Check(); err != nil {
		return nil, badRequest("%v", err)
	}
	if in.Price == nil && !up.Free && c.deps.Snapshots.Current().Catalog.Endpoints(model) == nil {
		return nil, badRequest("model %s: no upstream lists it, so it needs a price (or a free upstream)", model)
	}
	if c.before, err = c.upstreamModel(id, model); err != nil {
		return nil, err
	}
	c.after = in
	return in, c.deps.Upstreams.PutUpstreamModel(c.ctx, id, in, c.p.AccountID)
}

func deleteUpstreamModel(c *call) (any, error) {
	id, model := c.r.PathValue("id"), catalog.ModelID(c.r.PathValue("model"))
	c.target = "upstream:" + id + "/" + string(model)
	var err error
	if c.before, err = c.upstreamModel(id, model); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, c.deps.Upstreams.DeleteUpstreamModel(c.ctx, id, model)
}

// knownUpstream is the upstream a model row is for; it must exist.
func (c *call) knownUpstream(id string) (*upstream.Upstream, error) {
	up, err := c.upstream(id)
	if err == nil && up == nil {
		return nil, notFoundf("no upstream %q", id)
	}
	return up, err
}

// upstreamModel is the row as it stands, nil when there's none, for the
// audit entry.
func (c *call) upstreamModel(id string, model catalog.ModelID) (any, error) {
	all, err := c.deps.Upstreams.UpstreamModels(c.ctx)
	rows := all[id]
	if i := slices.IndexFunc(rows, func(e catalog.Explicit) bool { return e.Model == model }); i >= 0 {
		return rows[i], err
	}
	return nil, err
}
