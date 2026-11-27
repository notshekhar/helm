package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

const inlineColumns = `hash, caller_id, label, body, first_seen, last_seen`

func scanInline(r *sql.Rows) (p storage.InlinePolicy, err error) {
	var body string
	err = r.Scan(&p.Hash, &p.Caller, &p.Label, &body, at(&p.FirstSeen), at(&p.LastSeen))
	p.Body = []byte(body)
	return p, err
}

func (db *DB) SeenInline(ctx context.Context, hash, caller, label string, body []byte) error {
	now := stamp(time.Now())
	_, err := db.q(ctx).ExecContext(ctx, `insert into inline_policies (`+inlineColumns+`) values (?, ?, ?, ?, ?, ?)
		on conflict (hash) do update set last_seen = excluded.last_seen`, hash, caller, label, string(body), now, now)
	return err
}

func (db *DB) TouchInline(ctx context.Context, hash string) error {
	_, err := db.q(ctx).ExecContext(ctx, `update inline_policies set last_seen = ? where hash = ?`, stamp(time.Now()), hash)
	return err
}

func (db *DB) ListInline(ctx context.Context) ([]storage.InlinePolicy, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select `+inlineColumns+` from inline_policies order by last_seen desc`)
	return collect(rows, err, scanInline)
}

func (db *DB) Inline(ctx context.Context, hash string) (storage.InlinePolicy, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select `+inlineColumns+` from inline_policies where hash = ?`, hash)
	found, err := collect(rows, err, scanInline)
	if err == nil && len(found) == 0 {
		err = storage.ErrNotFound
	}
	if err != nil {
		return storage.InlinePolicy{}, err
	}
	return found[0], nil
}
