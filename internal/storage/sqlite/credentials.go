package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

func (db *DB) PutCredential(ctx context.Context, upstreamID, sealed, last4, setBy string) error {
	_, err := db.q(ctx).ExecContext(ctx, `insert into credentials (upstream_id, sealed, last4, set_by, set_at)
		values (?, ?, ?, ?, ?)
		on conflict (upstream_id) do update set sealed = excluded.sealed, last4 = excluded.last4,
			set_by = excluded.set_by, set_at = excluded.set_at`, upstreamID, sealed, last4, sqlNull(setBy), stamp(time.Now()))
	return err
}

func (db *DB) ListCredentials(ctx context.Context) ([]storage.Credential, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select upstream_id, last4, coalesce(set_by, ''), set_at from credentials order by upstream_id`)
	return collect(rows, err, func(r *sql.Rows) (c storage.Credential, err error) {
		return c, r.Scan(&c.UpstreamID, &c.Last4, &c.SetBy, at(&c.SetAt))
	})
}

func (db *DB) SealedCredentials(ctx context.Context) ([]storage.Sealed, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select upstream_id, sealed from credentials order by upstream_id`)
	return collect(rows, err, func(r *sql.Rows) (s storage.Sealed, err error) {
		return s, r.Scan(&s.UpstreamID, &s.Value)
	})
}

func (db *DB) ResealCredential(ctx context.Context, upstreamID, sealed string) error {
	_, err := db.q(ctx).ExecContext(ctx, `update credentials set sealed = ? where upstream_id = ?`, sealed, upstreamID)
	return err
}
