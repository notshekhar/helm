package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/storage"
)

func (db *DB) Ceilings(ctx context.Context) (map[caller.ID]caller.Ceiling, error) {
	callers, err := db.ListCallers(ctx)
	return storage.CeilingsOf(callers), err
}

// callerRow is one caller joined to one of its slots (or none).
type callerRow struct {
	id      caller.ID
	ceiling string
	n       sql.Null[int]
	created time.Time
}

func (db *DB) ListCallers(ctx context.Context) ([]storage.CallerInfo, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select c.id, c.ceiling, s.n, coalesce(s.created_at, '0001-01-01')
		from callers c left join caller_secrets s on s.caller_id = c.id order by c.id, s.n`)
	joined, err := collect(rows, err, func(r *sql.Rows) (c callerRow, err error) {
		return c, r.Scan(&c.id, &c.ceiling, &c.n, at(&c.created))
	})
	if err != nil {
		return nil, err
	}
	var out []storage.CallerInfo
	for _, row := range joined {
		if len(out) == 0 || out[len(out)-1].ID != row.id {
			info := storage.CallerInfo{ID: row.id, Secrets: []storage.SecretSlot{}}
			if err := json.Unmarshal([]byte(row.ceiling), &info.Ceiling); err != nil {
				return nil, fmt.Errorf("caller %s ceiling: %w", row.id, err)
			}
			out = append(out, info)
		}
		if row.n.Valid {
			last := &out[len(out)-1]
			last.Secrets = append(last.Secrets, storage.SecretSlot{N: row.n.V, CreatedAt: row.created})
		}
	}
	return out, nil
}

func (db *DB) CallerSecrets(ctx context.Context) ([]caller.Secret, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select caller_id, hash from caller_secrets order by caller_id, n`)
	return collect(rows, err, func(r *sql.Rows) (s caller.Secret, err error) {
		var hash []byte
		err = r.Scan(&s.Caller, &hash)
		copy(s.Hash[:], hash)
		return s, err
	})
}

func (db *DB) PutCeiling(ctx context.Context, id caller.ID, c caller.Ceiling) error {
	body, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into callers (id, ceiling) values (?, ?)
		on conflict (id) do update set ceiling = excluded.ceiling`, string(id), string(body))
	return err
}

// AddCallerSecret fills the caller's first free slot.
func (db *DB) AddCallerSecret(ctx context.Context, id caller.ID, hash caller.Hash) (int, error) {
	var n int
	err := db.q(ctx).QueryRowContext(ctx, `insert into caller_secrets (caller_id, n, hash, created_at)
		select c.id, slot.n, ?2, ?3 from callers c, (select 1 as n union all select 2) slot
		where c.id = ?1 and slot.n not in (select n from caller_secrets where caller_id = ?1)
		order by slot.n limit 1
		returning n`, string(id), hash[:], stamp(time.Now())).Scan(&n)
	if err == sql.ErrNoRows {
		var exists bool
		if err := db.q(ctx).QueryRowContext(ctx, `select exists (select 1 from callers where id = ?)`, string(id)).Scan(&exists); err != nil || !exists {
			return 0, notFound(orNoRows(err))
		}
		return 0, storage.ErrSecretSlotsFull
	}
	return n, err
}

func (db *DB) RemoveCallerSecret(ctx context.Context, id caller.ID, n int) error {
	return affected(db.q(ctx).ExecContext(ctx, `delete from caller_secrets where caller_id = ? and n = ?`, string(id), n))
}

func (db *DB) SeedCallers(ctx context.Context, ceilings map[caller.ID]caller.Ceiling) (int, error) {
	ids := slices.Sorted(maps.Keys(ceilings))
	return db.seed(ctx, "callers", len(ids), func(ctx context.Context, i int) error {
		return db.PutCeiling(ctx, ids[i], ceilings[ids[i]])
	})
}
