package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/upstream"
)

// ListUpstreams returns every upstream, enabled or not, by id.
func (db *DB) ListUpstreams(ctx context.Context) ([]upstream.Upstream, error) {
	rows, err := db.q(ctx).Query(ctx, `
		select id, adapter, base_url, credential, coalesce(catalog_key, ''), options, limits, free, enabled
		from upstreams order by id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (upstream.Upstream, error) {
		var u upstream.Upstream
		var options, limits []byte
		if err := row.Scan(&u.ID, &u.Adapter, &u.BaseURL, &u.Credential, &u.CatalogKey, &options, &limits, &u.Free, &u.Enabled); err != nil {
			return u, err
		}
		if err := json.Unmarshal(options, &u.Options); err != nil {
			return u, fmt.Errorf("upstream %s options: %w", u.ID, err)
		}
		if err := json.Unmarshal(limits, &u.Limits); err != nil {
			return u, fmt.Errorf("upstream %s limits: %w", u.ID, err)
		}
		return u, nil
	})
}

// SeedUpstreams fills an empty upstreams table and returns how many rows
// it wrote. A table that already has rows is left alone: once an operator
// has edited upstreams, a seed must never overwrite them.
func (db *DB) SeedUpstreams(ctx context.Context, ups []upstream.Upstream) (int, error) {
	written := 0
	err := db.Atomic(ctx, func(ctx context.Context) error {
		empty, err := db.lockEmpty(ctx, "upstreams")
		if err != nil || !empty {
			return err
		}
		for _, u := range ups {
			if err := db.PutUpstream(ctx, u); err != nil {
				return err
			}
			written++
		}
		return nil
	})
	return written, err
}

// PutUpstream adds an upstream or replaces every field of one.
func (db *DB) PutUpstream(ctx context.Context, u upstream.Upstream) error {
	options, err := json.Marshal(u.Options)
	if err != nil {
		return err
	}
	limits, err := json.Marshal(u.Limits)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).Exec(ctx, `
		insert into upstreams (id, adapter, base_url, credential, catalog_key, options, limits, free, enabled)
		values ($1, $2, $3, $4, nullif($5, ''), $6, $7, $8, $9)
		on conflict (id) do update set adapter = excluded.adapter, base_url = excluded.base_url,
			credential = excluded.credential, catalog_key = excluded.catalog_key, options = excluded.options,
			limits = excluded.limits, free = excluded.free, enabled = excluded.enabled, updated_at = now()`,
		u.ID, u.Adapter, u.BaseURL, u.Credential, u.CatalogKey, options, limits, u.Free, u.Enabled)
	return err
}

// SetUpstreamEnabled turns an upstream on or off.
func (db *DB) SetUpstreamEnabled(ctx context.Context, id string, enabled bool) error {
	tag, err := db.q(ctx).Exec(ctx, `update upstreams set enabled = $2, updated_at = now() where id = $1`, id, enabled)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return notFound(err)
}
