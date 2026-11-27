package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/storage"
)

// Ceilings are every caller's ceiling, for the snapshot.
func (db *DB) Ceilings(ctx context.Context) (map[caller.ID]caller.Ceiling, error) {
	callers, err := db.ListCallers(ctx)
	return storage.CeilingsOf(callers), err
}

// ListCallers lists callers with their secret slots.
func (db *DB) ListCallers(ctx context.Context) ([]storage.CallerInfo, error) {
	rows, err := db.q(ctx).Query(ctx, `select c.id, c.ceiling, s.n, s.created_at
		from callers c left join caller_secrets s on s.caller_id = c.id order by c.id, s.n`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storage.CallerInfo
	for rows.Next() {
		var id caller.ID
		var ceiling []byte
		var n *int
		var at *time.Time
		if err := rows.Scan(&id, &ceiling, &n, &at); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			info := storage.CallerInfo{ID: id, Secrets: []storage.SecretSlot{}}
			if err := json.Unmarshal(ceiling, &info.Ceiling); err != nil {
				return nil, fmt.Errorf("caller %s ceiling: %w", id, err)
			}
			out = append(out, info)
		}
		if n != nil {
			last := &out[len(out)-1]
			last.Secrets = append(last.Secrets, storage.SecretSlot{N: *n, CreatedAt: *at})
		}
	}
	return out, rows.Err()
}

// CallerSecrets are every live secret hash, for the snapshot.
func (db *DB) CallerSecrets(ctx context.Context) ([]caller.Secret, error) {
	rows, err := db.q(ctx).Query(ctx, `select caller_id, hash from caller_secrets order by caller_id, n`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (caller.Secret, error) {
		var s caller.Secret
		var hash []byte
		if err := row.Scan(&s.Caller, &hash); err != nil {
			return s, err
		}
		copy(s.Hash[:], hash)
		return s, nil
	})
}

// PutCeiling creates a caller or replaces its ceiling.
func (db *DB) PutCeiling(ctx context.Context, id caller.ID, c caller.Ceiling) error {
	body, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).Exec(ctx, `insert into callers (id, ceiling) values ($1, $2)
		on conflict (id) do update set ceiling = excluded.ceiling, updated_at = now()`, id, body)
	return err
}

// AddCallerSecret puts hash in the caller's first free slot and returns
// it. The caller must exist.
func (db *DB) AddCallerSecret(ctx context.Context, id caller.ID, hash caller.Hash) (int, error) {
	var n *int
	err := db.q(ctx).QueryRow(ctx, `insert into caller_secrets (caller_id, n, hash)
		select c.id, slot, $2 from callers c, (values (1), (2)) slots (slot)
		where c.id = $1 and slot not in (select n from caller_secrets where caller_id = $1)
		order by slot limit 1
		returning n`, id, hash[:]).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := db.ceiling(ctx, id); err != nil {
			return 0, err
		}
		return 0, storage.ErrSecretSlotsFull
	}
	if err != nil {
		return 0, err
	}
	return *n, nil
}

// RemoveCallerSecret empties one slot; the secret in it stops working on
// the next snapshot.
func (db *DB) RemoveCallerSecret(ctx context.Context, id caller.ID, n int) error {
	tag, err := db.q(ctx).Exec(ctx, `delete from caller_secrets where caller_id = $1 and n = $2`, id, n)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return notFound(err)
}

func (db *DB) ceiling(ctx context.Context, id caller.ID) (caller.Ceiling, error) {
	var c caller.Ceiling
	var body []byte
	if err := db.q(ctx).QueryRow(ctx, `select ceiling from callers where id = $1`, id).Scan(&body); err != nil {
		return c, notFound(err)
	}
	return c, json.Unmarshal(body, &c)
}

// SeedCallers writes the shipped ceilings into an empty callers table.
// Secrets are never seeded: each comes from `helm caller-secret`.
func (db *DB) SeedCallers(ctx context.Context, ceilings map[caller.ID]caller.Ceiling) (int, error) {
	written := 0
	err := db.Atomic(ctx, func(ctx context.Context) error {
		empty, err := db.lockEmpty(ctx, "callers")
		if err != nil || !empty {
			return err
		}
		for _, id := range slices.Sorted(maps.Keys(ceilings)) {
			if err := db.PutCeiling(ctx, id, ceilings[id]); err != nil {
				return err
			}
			written++
		}
		return nil
	})
	return written, err
}
