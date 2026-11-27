// Package storage is the contract between helm and its database. helm
// never imports a database driver: it opens storage by URL, and the
// adapter registered for that URL's scheme serves it — postgres:// today.
//
// To add a database, write a package that implements Store, registers a
// Driver for its scheme in init, and passes storagetest.Run. Import it for
// its side effect in cmd/helm/drivers.go.
package storage

import (
	"context"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/operator"
)

// ErrNotFound is the one "no such row" every adapter returns, so callers
// can tell a missing thing from a failure.
var ErrNotFound = operator.ErrNotFound

// Store is everything helm keeps. Every method joins the transaction its
// ctx carries (see Lifecycle.Atomic).
type Store interface {
	Lifecycle
	UpstreamStore
	CredentialStore
	PolicyStore
	CallerStore
	OverrideStore
	InlineStore
	AuditStore
	UsageStore
	// Operators is the dashboard's people, sessions and tokens.
	Operators() operator.Store
}

// Lifecycle is opening, schema, transactions and change notices.
type Lifecycle interface {
	Ping(ctx context.Context) error
	Close()
	// Migrate brings the schema up to date, returning what it applied.
	Migrate(ctx context.Context) ([]string, error)
	// RequireMigrated fails when the schema is behind this binary.
	RequireMigrated(ctx context.Context) error
	// Atomic runs fn in one transaction: every call fn makes with the ctx
	// it's given commits with the others or not at all. Nested calls join
	// the outer transaction.
	Atomic(ctx context.Context, fn func(ctx context.Context) error) error
	// ListenConfig calls ready once listening and changed after any
	// instance commits a config change, until the connection ends (an
	// error) or ctx does (nil). A database only one process uses can
	// call ready and wait for ctx: its own changes reload directly.
	ListenConfig(ctx context.Context, ready, changed func()) error
}

// AuditStore is the append-only record of every admin change.
type AuditStore interface {
	AppendAudit(ctx context.Context, e audit.Entry) error
	// ListAudit lists matching entries newest first, AuditLimit of them.
	ListAudit(ctx context.Context, f audit.Filter) ([]audit.Entry, error)
}

// AuditLimit is how many entries a page asking for n gets: 100 by
// default, never more than 1000.
func AuditLimit(n int) int { return pageSize(n, 100, 1000) }

// pageSize is n, or def when n is unset or over most.
func pageSize(n, def, most int) int {
	if n <= 0 || n > most {
		return def
	}
	return n
}
