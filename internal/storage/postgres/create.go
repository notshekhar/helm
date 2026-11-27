package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// errNoDatabase is Postgres's invalid_catalog_name: the server is up, the
// database isn't there yet.
const errNoDatabase = "3D000"

// EnsureDatabase creates the database url names when the server has no
// such database, connecting to the server's "postgres" database to do it.
// It reports whether it created one.
func EnsureDatabase(ctx context.Context, url string) (bool, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return false, fmt.Errorf("database URL: %w", err)
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err == nil {
		return false, conn.Close(ctx)
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != errNoDatabase {
		return false, fmt.Errorf("database: %w", err)
	}
	name := cfg.Database
	cfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return false, fmt.Errorf("database %s doesn't exist and couldn't be created: %w", name, err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "create database "+pgx.Identifier{name}.Sanitize()); err != nil {
		return false, fmt.Errorf("creating database %s: %w", name, err)
	}
	return true, nil
}
