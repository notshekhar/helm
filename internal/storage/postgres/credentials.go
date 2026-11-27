package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/notshekhar/helm/internal/storage"
)

// PutCredential stores (or replaces) an upstream's sealed key.
func (db *DB) PutCredential(ctx context.Context, upstreamID, sealed, last4, setBy string) error {
	_, err := db.q(ctx).Exec(ctx, `insert into credentials (upstream_id, sealed, last4, set_by, set_at)
		values ($1, $2, $3, nullif($4, ''), now())
		on conflict (upstream_id) do update set sealed = excluded.sealed, last4 = excluded.last4,
			set_by = excluded.set_by, set_at = excluded.set_at`, upstreamID, sealed, last4, setBy)
	return err
}

// ListCredentials says which upstreams have a stored key — not the key.
func (db *DB) ListCredentials(ctx context.Context) ([]storage.Credential, error) {
	rows, err := db.q(ctx).Query(ctx, `select upstream_id, last4, coalesce(set_by, ''), set_at from credentials order by upstream_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (storage.Credential, error) {
		var c storage.Credential
		return c, r.Scan(&c.UpstreamID, &c.Last4, &c.SetBy, &c.SetAt)
	})
}

// SealedCredentials returns every sealed key: for decrypting at boot and
// for re-wrapping during a KEK rotation.
func (db *DB) SealedCredentials(ctx context.Context) ([]storage.Sealed, error) {
	rows, err := db.q(ctx).Query(ctx, `select upstream_id, sealed from credentials order by upstream_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (storage.Sealed, error) {
		var s storage.Sealed
		return s, r.Scan(&s.UpstreamID, &s.Value)
	})
}

// ResealCredential swaps a sealed value for its re-wrapped form,
// leaving who set it and when alone.
func (db *DB) ResealCredential(ctx context.Context, upstreamID, sealed string) error {
	_, err := db.q(ctx).Exec(ctx, `update credentials set sealed = $2 where upstream_id = $1`, upstreamID, sealed)
	return err
}
