// Package sqlite is helm's storage adapter for one SQLite file: helm on a
// single machine with nothing else to run. It registers the sqlite://
// scheme — sqlite:///abs/path/helm.db, sqlite://relative.db, or
// sqlite://~/.helm/helm.db. One helm process per file: SQLite can't tell
// another process that config changed (see ListenConfig).
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // the pure-Go driver, so helm still builds with CGO off

	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/storage"
)

// DB is one SQLite file. It holds a single connection: SQLite has one
// writer anyway, and one connection means a transaction never waits on
// another of helm's own.
type DB struct {
	sql *sql.DB
}

var _ storage.Store = (*DB)(nil)

func init() { storage.Register("sqlite", driver{}) }

type driver struct{}

func (driver) Open(ctx context.Context, url string, opts storage.Options) (storage.Store, error) {
	path, err := pathOf(url)
	if err != nil {
		return nil, err
	}
	return Open(ctx, path, opts.Create)
}

// pathOf is the file a sqlite:// URL names, with ~ expanded.
func pathOf(url string) (string, error) {
	path, ok := strings.CutPrefix(url, "sqlite://")
	if !ok || path == "" {
		return "", fmt.Errorf("database URL %q: want sqlite:///path/to/helm.db", url)
	}
	if rest, home := strings.CutPrefix(path, "~/"); home {
		dir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(dir, rest)
	}
	return path, nil
}

// Open opens the file at path. create makes it (and its folder) when it
// isn't there; without it a missing file is an error, not a fresh
// database that would silently start empty.
func Open(ctx context.Context, path string, create bool) (*DB, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, fmt.Errorf("database %s doesn't exist", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
	}
	conn, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return &DB{sql: conn}, nil
}

func (db *DB) Ping(ctx context.Context) error { return db.sql.PingContext(ctx) }

func (db *DB) Close() { db.sql.Close() }

// ListenConfig only waits: one process uses the file, and its own admin
// changes reload the snapshot directly, so there's nobody to hear from.
func (db *DB) ListenConfig(ctx context.Context, ready, _ func()) error {
	ready()
	<-ctx.Done()
	return nil
}

// Operators is the operator.Store over this file.
func (db *DB) Operators() operator.Store { return &Operators{db: db} }

// notFound turns "no rows" into storage.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrNotFound
	}
	return err
}

// affected is ErrNotFound when a write touched no row.
func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return notFound(orNoRows(err))
	}
	return nil
}

func orNoRows(err error) error {
	if err == nil {
		return sql.ErrNoRows
	}
	return err
}
