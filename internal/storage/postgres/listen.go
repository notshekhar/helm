package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ConfigChannel is what migration 0004's triggers notify on.
const ConfigChannel = "helm_config"

// ListenConfig calls changed for every config change any instance
// commits, until ctx ends or the connection drops (the error says which;
// the caller reconnects). ready runs once the LISTEN is in place, so a
// caller can reload then without missing a change made in between.
func (db *DB) ListenConfig(ctx context.Context, ready, changed func()) error {
	pooled, err := db.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// Taken out of the pool for good: a connection still LISTENing must
	// never be handed to a query.
	conn := pooled.Hijack()
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "listen "+pgx.Identifier{ConfigChannel}.Sanitize()); err != nil {
		return err
	}
	ready()
	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			return err
		}
		changed()
	}
}
