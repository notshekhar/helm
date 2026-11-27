package storage

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/upstream"
)

// The operator-edited config: upstreams and their models and keys, named
// policies, callers, catalog overrides, and the inline policies seen. A
// change to any of these must reach ListenConfig on every instance.

// UpstreamStore keeps the provider accounts and their explicit models.
type UpstreamStore interface {
	ListUpstreams(ctx context.Context) ([]upstream.Upstream, error)
	PutUpstream(ctx context.Context, u upstream.Upstream) error
	SetUpstreamEnabled(ctx context.Context, id string, enabled bool) error
	// SeedUpstreams fills an empty table and reports how many it added;
	// a table with rows is left alone. Every Seed method works this way.
	SeedUpstreams(ctx context.Context, ups []upstream.Upstream) (int, error)

	UpstreamModels(ctx context.Context) (map[string][]catalog.Explicit, error)
	PutUpstreamModel(ctx context.Context, upstreamID string, e catalog.Explicit, by string) error
	DeleteUpstreamModel(ctx context.Context, upstreamID string, model catalog.ModelID) error
}

// CredentialStore keeps provider keys sealed by internal/secret; it never
// sees one in the clear.
type CredentialStore interface {
	PutCredential(ctx context.Context, upstreamID, sealed, last4, setBy string) error
	ListCredentials(ctx context.Context) ([]Credential, error)
	SealedCredentials(ctx context.Context) ([]Sealed, error)
	ResealCredential(ctx context.Context, upstreamID, sealed string) error
}

// PolicyStore keeps every version of every named policy, append-only, and
// which version each name serves. Bodies come back byte for byte.
type PolicyStore interface {
	PolicyHeads(ctx context.Context) ([]PolicyVersion, error)
	NamedPolicies(ctx context.Context) ([]*policy.Policy, error)
	PolicyVersions(ctx context.Context, name string) ([]PolicyVersion, error)
	// SavePolicy adds the next version and makes it the head.
	SavePolicy(ctx context.Context, name string, body []byte, note, by string) (int64, error)
	SetPolicyHead(ctx context.Context, name string, version int64) error
	SeedPolicies(ctx context.Context, bodies [][]byte) (int, error)
}

// CallerStore keeps each caller's ceiling and its two secret slots.
type CallerStore interface {
	Ceilings(ctx context.Context) (map[caller.ID]caller.Ceiling, error)
	ListCallers(ctx context.Context) ([]CallerInfo, error)
	CallerSecrets(ctx context.Context) ([]caller.Secret, error)
	PutCeiling(ctx context.Context, id caller.ID, c caller.Ceiling) error
	// AddCallerSecret fills a free slot (1 or 2) and returns it, or fails
	// with ErrSecretSlotsFull.
	AddCallerSecret(ctx context.Context, id caller.ID, hash caller.Hash) (int, error)
	RemoveCallerSecret(ctx context.Context, id caller.ID, n int) error
	SeedCallers(ctx context.Context, ceilings map[caller.ID]caller.Ceiling) (int, error)
}

// OverrideStore keeps the fixes on top of models.dev, by key.
type OverrideStore interface {
	ListOverrides(ctx context.Context) ([]CatalogOverride, error)
	CatalogOverrides(ctx context.Context) (catalog.Overrides, error)
	PutOverride(ctx context.Context, key string, patch catalog.Override, note, by string) error
	DeleteOverride(ctx context.Context, key string) error
}

// InlineStore records the inline policies products send. It's written in
// the background and isn't config: no change notice.
type InlineStore interface {
	// SeenInline records a first sight, or refreshes last seen.
	SeenInline(ctx context.Context, hash, caller, label string, body []byte) error
	TouchInline(ctx context.Context, hash string) error
	ListInline(ctx context.Context) ([]InlinePolicy, error)
	Inline(ctx context.Context, hash string) (InlinePolicy, error)
}

// ErrSecretSlotsFull: a caller already has two live secrets; remove one
// before adding the next.
var ErrSecretSlotsFull = errors.New("the caller already has two secrets; remove one first")

// CredentialAAD binds a sealed key to its row: sealed for one upstream,
// it won't open as another's.
func CredentialAAD(upstreamID string) string { return "upstream:" + upstreamID }

// CallerInfo is a caller as the dashboard shows it: never a secret or
// its hash, only which slots are filled and when.
type CallerInfo struct {
	ID      caller.ID      `json:"id"`
	Ceiling caller.Ceiling `json:"ceiling"`
	Secrets []SecretSlot   `json:"secrets"`
}

type SecretSlot struct {
	N         int       `json:"n"`
	CreatedAt time.Time `json:"createdAt"`
}

// Credential is a stored provider key as far as anyone may see it: never
// the key, only its last four characters and who set it.
type Credential struct {
	UpstreamID string    `json:"upstream"`
	Last4      string    `json:"last4"`
	SetBy      string    `json:"setBy,omitempty"`
	SetAt      time.Time `json:"setAt"`
}

// Sealed is a stored key as internal/secret sealed it.
type Sealed struct {
	UpstreamID string
	Value      string
}

// InlinePolicy is an inline policy a product has sent.
type InlinePolicy struct {
	Hash      string         `json:"hash"`
	Caller    string         `json:"caller"`
	Label     string         `json:"label"`
	Body      jsontext.Value `json:"body"`
	FirstSeen time.Time      `json:"firstSeen"`
	LastSeen  time.Time      `json:"lastSeen"`
}

// PolicyVersion is one saved version of a named policy.
type PolicyVersion struct {
	Name      string         `json:"name"`
	Version   int64          `json:"version"`
	Body      jsontext.Value `json:"body"`
	Note      string         `json:"note"`
	CreatedBy string         `json:"createdBy,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
}

// CatalogOverride is one row of catalog_overrides.
type CatalogOverride struct {
	Key       string           `json:"key"`
	Patch     catalog.Override `json:"patch"`
	Note      string           `json:"note"`
	UpdatedBy string           `json:"updatedBy,omitzero"`
	UpdatedAt time.Time        `json:"updatedAt"`
}
