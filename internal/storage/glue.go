package storage

import (
	"fmt"
	"strings"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
)

// Database-neutral steps every adapter takes the same way.

// ParseHeads parses the serving versions, for NamedPolicies.
func ParseHeads(heads []PolicyVersion) ([]*policy.Policy, error) {
	out := make([]*policy.Policy, 0, len(heads))
	for _, h := range heads {
		p, err := policy.Parse(h.Body)
		if err != nil {
			return nil, fmt.Errorf("policy %s v%d: %w", h.Name, h.Version, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// CeilingsOf maps each caller to its ceiling, for Ceilings.
func CeilingsOf(callers []CallerInfo) map[caller.ID]caller.Ceiling {
	out := make(map[caller.ID]caller.Ceiling, len(callers))
	for _, c := range callers {
		out[c.ID] = c.Ceiling
	}
	return out
}

// OverridesByKey maps each override row to its key, for CatalogOverrides.
func OverridesByKey(rows []CatalogOverride) catalog.Overrides {
	out := make(catalog.Overrides, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Patch
	}
	return out
}

// TenantPrefix is what daily totals group by: the product part of a
// tenant, "oboe" of "oboe:user:7". Per-user spend is the product's business.
func TenantPrefix(tenant string) string {
	prefix, _, _ := strings.Cut(tenant, ":")
	return prefix
}
