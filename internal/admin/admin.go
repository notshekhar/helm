// Package admin is helm's admin API, /admin/* on the admin listener
// (docs/helm/operators.md). It's for operators — people — never callers.
// Every route is declared once, in routes.go, with the permission it
// needs, whether it needs a step-up, and the audit action it records;
// nothing else registers a route.
package admin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/policy"
	router "github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/secret"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

// Credentials is where sealed provider keys live.
type Credentials interface {
	PutCredential(ctx context.Context, upstreamID, sealed, last4, setBy string) error
	ListCredentials(ctx context.Context) ([]storage.Credential, error)
}

// UpstreamStore is where upstreams live.
type UpstreamStore interface {
	ListUpstreams(ctx context.Context) ([]upstream.Upstream, error)
	PutUpstream(ctx context.Context, u upstream.Upstream) error
	SetUpstreamEnabled(ctx context.Context, id string, enabled bool) error
	// An upstream's explicit models (catalog.Explicit).
	UpstreamModels(ctx context.Context) (map[string][]catalog.Explicit, error)
	PutUpstreamModel(ctx context.Context, upstreamID string, e catalog.Explicit, by string) error
	DeleteUpstreamModel(ctx context.Context, upstreamID string, model catalog.ModelID) error
}

// PolicyStore keeps every version of every named policy.
type PolicyStore interface {
	PolicyHeads(ctx context.Context) ([]storage.PolicyVersion, error)
	PolicyVersions(ctx context.Context, name string) ([]storage.PolicyVersion, error)
	SavePolicy(ctx context.Context, name string, body []byte, note, by string) (int64, error)
	SetPolicyHead(ctx context.Context, name string, version int64) error
}

// CallerStore keeps callers' ceilings and secret hashes.
type CallerStore interface {
	ListCallers(ctx context.Context) ([]storage.CallerInfo, error)
	PutCeiling(ctx context.Context, id caller.ID, c caller.Ceiling) error
	AddCallerSecret(ctx context.Context, id caller.ID, hash caller.Hash) (int, error)
	RemoveCallerSecret(ctx context.Context, id caller.ID, n int) error
}

// OverrideStore keeps the fixes on top of models.dev.
type OverrideStore interface {
	ListOverrides(ctx context.Context) ([]storage.CatalogOverride, error)
	PutOverride(ctx context.Context, key string, patch catalog.Override, note, by string) error
	DeleteOverride(ctx context.Context, key string) error
}

// InlineStore is the inline policies products have sent.
type InlineStore interface {
	ListInline(ctx context.Context) ([]storage.InlinePolicy, error)
	Inline(ctx context.Context, hash string) (storage.InlinePolicy, error)
}

// Snapshots is the config serving now; *snapshot.Holder.
type Snapshots interface {
	Current() *snapshot.Snapshot
	LastError() error
}

// Reloader checks an edit before it commits and swaps it in after;
// *reload.Reloader.
type Reloader interface {
	Check(ctx context.Context) error
	Reload(ctx context.Context) error
}

// RouterView is what the dashboard sees of the router; *route.Router.
type RouterView interface {
	Health() []router.EndpointHealth
	ResetHealth(endpoint string)
	DryRun(draft *policy.Policy, req router.DryRunRequest) (router.DryRun, error)
}

// UsageReader reads recorded usage; storage.Store.
type UsageReader interface {
	UsageDays(ctx context.Context, from, to time.Time) ([]storage.UsageDay, error)
	RecentUsage(ctx context.Context, f storage.UsageFilter) ([]storage.UsageEvent, error)
	UsageLive(ctx context.Context, since, now time.Time) ([]storage.UpstreamLive, error)
	SpendSince(ctx context.Context, from time.Time) ([]storage.UpstreamSpend, error)
}

// KeyTester makes a one-token call to an upstream with a candidate key,
// so a wrong key is caught before it replaces a working one.
type KeyTester func(ctx context.Context, upstreamID, key string) error

// Deps is everything the admin API reaches.
type Deps struct {
	Operators *operator.Service
	Audit     audit.Store
	// Atomic runs a change and its audit entry in one transaction.
	Atomic      func(ctx context.Context, fn func(ctx context.Context) error) error
	Credentials Credentials
	Keyring     *secret.Keyring // nil: no HELM_KEK, so keys can't be stored
	StoredKeys  *adapter.StoredKeys
	TestKey     KeyTester
	Upstreams   UpstreamStore
	Policies    PolicyStore
	Callers     CallerStore
	Overrides   OverrideStore
	Inline      InlineStore
	Snapshots   Snapshots
	Reloader    Reloader
	Router      RouterView
	Usage       UsageReader
	// ReloadCatalog fetches models.dev now and swaps the result in.
	ReloadCatalog func(context.Context) error
	// TestUpstream makes a one-token call with an upstream's own key.
	TestUpstream func(ctx context.Context, upstreamID string) error
	Now          func() time.Time
}

// check refuses a Deps missing something a route reaches: found at boot,
// not on the first operator's click. Keyring alone may be nil (no KEK).
func (d Deps) check() error {
	missing := map[string]bool{
		"Operators": d.Operators == nil, "Audit": d.Audit == nil, "Atomic": d.Atomic == nil,
		"Credentials": d.Credentials == nil, "StoredKeys": d.StoredKeys == nil, "TestKey": d.TestKey == nil,
		"Upstreams": d.Upstreams == nil, "Policies": d.Policies == nil, "Callers": d.Callers == nil,
		"Snapshots": d.Snapshots == nil, "Reloader": d.Reloader == nil, "Router": d.Router == nil,
		"Usage": d.Usage == nil, "ReloadCatalog": d.ReloadCatalog == nil, "Now": d.Now == nil,
		"Overrides": d.Overrides == nil, "Inline": d.Inline == nil, "TestUpstream": d.TestUpstream == nil,
	}
	var names []string
	for name, isMissing := range missing {
		if isMissing {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		slices.Sort(names)
		return fmt.Errorf("admin API: missing %s", strings.Join(names, ", "))
	}
	return nil
}
