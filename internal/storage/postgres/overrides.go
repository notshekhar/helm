package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/storage"
)

// ListOverrides lists every override, by key.
func (db *DB) ListOverrides(ctx context.Context) ([]storage.CatalogOverride, error) {
	rows, err := db.q(ctx).Query(ctx, `select key, patch, note, coalesce(updated_by, ''), updated_at
		from catalog_overrides order by key`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storage.CatalogOverride, error) {
		var o storage.CatalogOverride
		var patch []byte
		if err := row.Scan(&o.Key, &patch, &o.Note, &o.UpdatedBy, &o.UpdatedAt); err != nil {
			return o, err
		}
		if err := json.Unmarshal(patch, &o.Patch); err != nil {
			return o, fmt.Errorf("override %s: %w", o.Key, err)
		}
		return o, nil
	})
}

// CatalogOverrides are the rows as the snapshot uses them.
func (db *DB) CatalogOverrides(ctx context.Context) (catalog.Overrides, error) {
	rows, err := db.ListOverrides(ctx)
	return storage.OverridesByKey(rows), err
}

// PutOverride adds or replaces the override at key.
func (db *DB) PutOverride(ctx context.Context, key string, patch catalog.Override, note, by string) error {
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).Exec(ctx, `insert into catalog_overrides (key, patch, note, updated_by) values ($1, $2, $3, nullif($4, ''))
		on conflict (key) do update set patch = excluded.patch, note = excluded.note,
			updated_by = excluded.updated_by, updated_at = now()`, key, body, note, by)
	return err
}

// DeleteOverride removes the override at key; models.dev's values return.
func (db *DB) DeleteOverride(ctx context.Context, key string) error {
	tag, err := db.q(ctx).Exec(ctx, `delete from catalog_overrides where key = $1`, key)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return notFound(err)
}
