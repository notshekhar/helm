package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/notshekhar/helm/internal/storage"
)

// migrateLockKey is the Postgres advisory lock that keeps two `helm migrate`
// runs from applying the same file at once. Any constant works as long as
// nothing else in helm's database uses it; 7300 is helm's API port.
const migrateLockKey = 7300_0001

const createMigrationsTable = `
create table if not exists schema_migrations (
  version     int primary key,
  name        text not null,
  applied_at  timestamptz not null default now()
)`

// Migrate applies every pending migration, each in its own transaction, and
// returns the names it applied.
func (db *DB) Migrate(ctx context.Context) ([]string, error) {
	all, err := storage.LoadMigrations(embedded)
	if err != nil {
		return nil, err
	}
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "select pg_advisory_lock($1)", migrateLockKey); err != nil {
		return nil, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), "select pg_advisory_unlock($1)", migrateLockKey)

	if _, err := conn.Exec(ctx, createMigrationsTable); err != nil {
		return nil, err
	}
	current, err := appliedVersion(ctx, conn)
	if err != nil {
		return nil, err
	}
	var applied []string
	for _, m := range all[current:] {
		if err := apply(ctx, conn.Conn(), m); err != nil {
			return applied, fmt.Errorf("migration %s: %w", m.Name, err)
		}
		applied = append(applied, m.Name)
	}
	return applied, nil
}

// RequireMigrated fails when the database is behind this binary. `helm
// serve` never migrates on its own: schema changes are a deliberate step.
func (db *DB) RequireMigrated(ctx context.Context) error {
	all, err := storage.LoadMigrations(embedded)
	if err != nil {
		return err
	}
	current, err := appliedVersion(ctx, db.pool)
	if err != nil {
		return err
	}
	switch {
	case current < len(all):
		return fmt.Errorf("database is at migration %d, this helm needs %d: run `helm migrate`", current, len(all))
	case current > len(all):
		return fmt.Errorf("database is at migration %d, newer than this helm (%d): deploy a newer helm", current, len(all))
	}
	return nil
}

// rowQuerier is what both a pool and a single connection offer.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// appliedVersion is the newest migration applied, or 0 for a database helm
// has never touched.
// Two queries, not one: Postgres resolves table names when it parses, so a
// single query naming schema_migrations fails before the table exists.
func appliedVersion(ctx context.Context, q rowQuerier) (int, error) {
	var exists bool
	if err := q.QueryRow(ctx, "select to_regclass('schema_migrations') is not null").Scan(&exists); err != nil || !exists {
		return 0, err
	}
	var v int
	err := q.QueryRow(ctx, "select coalesce(max(version), 0) from schema_migrations").Scan(&v)
	return v, err
}

func apply(ctx context.Context, conn *pgx.Conn, m storage.Migration) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "insert into schema_migrations (version, name) values ($1, $2)", m.Version, m.Name)
		return err
	})
}
