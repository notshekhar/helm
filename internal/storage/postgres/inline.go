package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/notshekhar/helm/internal/storage"
)

// SeenInline records a first sight of hash, or refreshes when it was last
// seen.
func (db *DB) SeenInline(ctx context.Context, hash, caller, label string, body []byte) error {
	_, err := db.q(ctx).Exec(ctx, `insert into inline_policies (hash, caller_id, label, body) values ($1, $2, $3, $4)
		on conflict (hash) do update set last_seen = now()`, hash, caller, label, body)
	return err
}

// TouchInline marks hash seen now; a hash never recorded is left alone.
func (db *DB) TouchInline(ctx context.Context, hash string) error {
	_, err := db.q(ctx).Exec(ctx, `update inline_policies set last_seen = now() where hash = $1`, hash)
	return err
}

// ListInline lists inline policies, most recently seen first.
func (db *DB) ListInline(ctx context.Context) ([]storage.InlinePolicy, error) {
	rows, err := db.q(ctx).Query(ctx, `select hash, caller_id, label, body, first_seen, last_seen
		from inline_policies order by last_seen desc`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanInline)
}

// Inline is one inline policy by hash.
func (db *DB) Inline(ctx context.Context, hash string) (storage.InlinePolicy, error) {
	rows, err := db.q(ctx).Query(ctx, `select hash, caller_id, label, body, first_seen, last_seen
		from inline_policies where hash = $1`, hash)
	if err != nil {
		return storage.InlinePolicy{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanInline)
	return p, notFound(err)
}

func scanInline(row pgx.CollectableRow) (storage.InlinePolicy, error) {
	var p storage.InlinePolicy
	var body []byte // scanned plain so pgx doesn't decode it
	err := row.Scan(&p.Hash, &p.Caller, &p.Label, &body, &p.FirstSeen, &p.LastSeen)
	p.Body = body
	return p, err
}
