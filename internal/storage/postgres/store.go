// Package postgres is helm's storage adapter for Postgres (13 or later;
// tested on 19). It registers the postgres:// and postgresql:// schemes;
// import it for that side effect. Several helm instances can share one
// database: config changes reach them all through LISTEN/NOTIFY.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/notshekhar/helm/internal/storage"
)

// connectTimeout bounds the first connection, so a wrong URL fails boot
// quickly instead of hanging.
const connectTimeout = 10 * time.Second

// DB is a pool of connections to helm's own database.
type DB struct {
	pool *pgxpool.Pool
}

var _ storage.Store = (*DB)(nil)

func init() {
	for _, scheme := range []string{"postgres", "postgresql"} {
		storage.Register(scheme, driver{})
	}
}

type driver struct{}

// Open connects, first creating the database when opts.Create says so and
// the server has none by that name.
func (driver) Open(ctx context.Context, url string, opts storage.Options) (storage.Store, error) {
	if opts.Create {
		if _, err := EnsureDatabase(ctx, url); err != nil {
			return nil, err
		}
	}
	return Open(ctx, url)
}

// Open connects and checks the database answers.
func Open(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	return &DB{pool: pool}, nil
}

// Ping reports whether the database answers.
func (db *DB) Ping(ctx context.Context) error {
	return db.pool.Ping(ctx)
}

// Close releases every connection.
func (db *DB) Close() {
	db.pool.Close()
}
