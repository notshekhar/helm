package caller

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/match"
)

// Ceiling is the most a caller may ever use. Every policy it uses, named
// or inline, is cut down to it first — the one limit only an operator sets
// (docs/helm/callers.md).
type Ceiling struct {
	Upstreams      []string        `json:"upstreams"`
	Models         []string        `json:"models"`
	Kinds          []string        `json:"kinds,omitempty"` // empty = every kind
	Tenants        []string        `json:"tenants"`
	MaxPrice       *match.PriceCap `json:"maxPrice,omitempty"`
	InlinePolicies bool            `json:"inlinePolicies"`
}

// AllowsTenant reports whether the caller may label a request tenant.
func (c Ceiling) AllowsTenant(tenant string) bool { return match.Any(c.Tenants, tenant) }

// AllowsModel reports whether the caller may use the public model at all.
func (c Ceiling) AllowsModel(m catalog.ModelID) bool { return match.Any(c.Models, string(m)) }

// AllowsEndpoint reports whether the caller may reach ep.
func (c Ceiling) AllowsEndpoint(ep catalog.Endpoint) bool {
	return match.Any(c.Upstreams, ep.Upstream) &&
		c.AllowsModel(ep.Model) &&
		(len(c.Kinds) == 0 || slices.Contains(c.Kinds, string(ep.Kind))) &&
		c.MaxPrice.Allows(ep.Price)
}

//go:embed callers.json
var defaultCallers []byte

// DefaultCeilings are the seeded ceilings for oboe, market and internal.
func DefaultCeilings() (map[ID]Ceiling, error) {
	var rows []struct {
		ID      ID      `json:"id"`
		Ceiling Ceiling `json:"ceiling"`
	}
	if err := json.Unmarshal(defaultCallers, &rows, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("callers.json: %w", err)
	}
	out := make(map[ID]Ceiling, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Ceiling
	}
	return out, nil
}

// IDs lists the callers that have a secret.
func (r *Registry) IDs() []ID {
	var ids []ID
	for _, id := range r.byHash {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// CheckCeilings makes sure every caller with a secret has a ceiling, so a
// typo in HELM_CALLER_SECRETS fails boot rather than every request.
func CheckCeilings(r *Registry, ceilings map[ID]Ceiling) error {
	for _, id := range r.IDs() {
		if _, ok := ceilings[id]; !ok {
			return fmt.Errorf("caller %s has a secret but no ceiling", id)
		}
	}
	return nil
}
