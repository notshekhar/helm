package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/storage"
)

func (db *DB) ListOverrides(ctx context.Context) ([]storage.CatalogOverride, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select key, patch, note, coalesce(updated_by, ''), updated_at
		from catalog_overrides order by key`)
	return collect(rows, err, func(r *sql.Rows) (o storage.CatalogOverride, err error) {
		var patch string
		if err := r.Scan(&o.Key, &patch, &o.Note, &o.UpdatedBy, at(&o.UpdatedAt)); err != nil {
			return o, err
		}
		if err := json.Unmarshal([]byte(patch), &o.Patch); err != nil {
			return o, fmt.Errorf("override %s: %w", o.Key, err)
		}
		return o, nil
	})
}

func (db *DB) CatalogOverrides(ctx context.Context) (catalog.Overrides, error) {
	rows, err := db.ListOverrides(ctx)
	return storage.OverridesByKey(rows), err
}

func (db *DB) PutOverride(ctx context.Context, key string, patch catalog.Override, note, by string) error {
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into catalog_overrides (key, patch, note, updated_by, updated_at) values (?, ?, ?, ?, ?)
		on conflict (key) do update set patch = excluded.patch, note = excluded.note,
			updated_by = excluded.updated_by, updated_at = excluded.updated_at`, key, string(body), note, sqlNull(by), stamp(time.Now()))
	return err
}

func (db *DB) DeleteOverride(ctx context.Context, key string) error {
	return affected(db.q(ctx).ExecContext(ctx, `delete from catalog_overrides where key = ?`, key))
}
