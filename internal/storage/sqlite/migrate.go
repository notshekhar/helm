package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

// embedded is this adapter's schema, read by storage.LoadMigrations.
//
//go:embed migrations/*.sql
var embedded embed.FS

// Migrate applies every pending migration, each in its own transaction.
// One process owns the file, so there's no other migrate to lock out.
func (db *DB) Migrate(ctx context.Context) ([]string, error) {
	all, err := storage.LoadMigrations(embedded)
	if err != nil {
		return nil, err
	}
	if _, err := db.sql.ExecContext(ctx, `create table if not exists schema_migrations (
		version integer primary key, name text not null, applied_at text not null)`); err != nil {
		return nil, err
	}
	current, err := db.appliedVersion(ctx)
	if err != nil {
		return nil, err
	}
	var applied []string
	for _, m := range all[min(current, len(all)):] {
		if err := db.apply(ctx, m); err != nil {
			return applied, fmt.Errorf("migration %s: %w", m.Name, err)
		}
		applied = append(applied, m.Name)
	}
	return applied, nil
}

// RequireMigrated fails when the file is behind this binary, or ahead.
func (db *DB) RequireMigrated(ctx context.Context) error {
	all, err := storage.LoadMigrations(embedded)
	if err != nil {
		return err
	}
	current, err := db.appliedVersion(ctx)
	switch {
	case err != nil:
		return err
	case current < len(all):
		return fmt.Errorf("database is at migration %d, this helm needs %d: run `helm migrate`", current, len(all))
	case current > len(all):
		return fmt.Errorf("database is at migration %d, newer than this helm (%d): use a newer helm", current, len(all))
	}
	return nil
}

func (db *DB) appliedVersion(ctx context.Context) (int, error) {
	var exists bool
	err := db.sql.QueryRowContext(ctx, `select exists (select 1 from sqlite_master where name = 'schema_migrations')`).Scan(&exists)
	if err != nil || !exists {
		return 0, err
	}
	var v int
	return v, db.sql.QueryRowContext(ctx, `select coalesce(max(version), 0) from schema_migrations`).Scan(&v)
}

func (db *DB) apply(ctx context.Context, m storage.Migration) error {
	return db.Atomic(ctx, func(ctx context.Context) error {
		if _, err := db.q(ctx).ExecContext(ctx, m.SQL); err != nil {
			return err
		}
		_, err := db.q(ctx).ExecContext(ctx, `insert into schema_migrations (version, name, applied_at) values (?, ?, ?)`,
			m.Version, m.Name, stamp(time.Now()))
		return err
	})
}

// sqlNull is a value, or NULL when it's the zero value.
func sqlNull[T comparable](v T) sql.Null[T] {
	var zero T
	return sql.Null[T]{V: v, Valid: v != zero}
}
