package admin

import (
	"github.com/notshekhar/helm/internal/catalog"
)

// Live state: endpoint health and the catalog in use.

func listHealth(c *call) (any, error) { return orEmpty(c.deps.Router.Health()), nil }

func resetHealth(c *call) (any, error) {
	in, err := decode[struct {
		Endpoint string `json:"endpoint"`
	}](c)
	if err != nil {
		return nil, err
	}
	c.target = "endpoint:" + in.Endpoint
	c.afterCommit = append(c.afterCommit, func() { c.deps.Router.ResetHealth(in.Endpoint) })
	return map[string]string{"endpoint": in.Endpoint}, nil
}

type catalogModel struct {
	ID        catalog.ModelID   `json:"id"`
	Name      string            `json:"name"`
	Endpoints []catalogEndpoint `json:"endpoints"`
}

type catalogEndpoint struct {
	Upstream      string           `json:"upstream"`
	UpstreamModel string           `json:"upstreamModel"`
	Kind          catalog.Kind     `json:"kind"`
	InputPrice    catalog.MicroUSD `json:"inputPrice"` // per million tokens
	OutputPrice   catalog.MicroUSD `json:"outputPrice"`
	Context       int              `json:"context,omitzero"`
	Deprecated    bool             `json:"deprecated,omitzero"`
}

func catalogView(c *call) (any, error) {
	snap := c.deps.Snapshots.Current()
	models := snap.Catalog.Models()
	out := make([]catalogModel, 0, len(models))
	for _, m := range models {
		eps := snap.Catalog.Endpoints(m)
		row := catalogModel{ID: m, Endpoints: make([]catalogEndpoint, 0, len(eps))}
		for _, ep := range eps {
			row.Name = ep.Name
			row.Endpoints = append(row.Endpoints, catalogEndpoint{Upstream: ep.Upstream, UpstreamModel: ep.UpstreamModel,
				Kind: ep.Kind, InputPrice: ep.Price.Input, OutputPrice: ep.Price.Output, Context: ep.Limits.Context,
				Deprecated: ep.Deprecated})
		}
		out = append(out, row)
	}
	return map[string]any{"version": snap.Version, "models": out, "unmapped": orEmpty(snap.Catalog.Unmapped())}, nil
}

func reloadCatalog(c *call) (any, error) {
	c.target = "catalog"
	before := c.deps.Snapshots.Current().Version
	if err := c.deps.ReloadCatalog(c.ctx); err != nil {
		return nil, badRequest("models.dev refresh: %v", err)
	}
	c.before, c.after = map[string]int64{"version": before}, map[string]int64{"version": c.deps.Snapshots.Current().Version}
	return c.after, nil
}
