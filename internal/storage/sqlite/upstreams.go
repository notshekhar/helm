package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/upstream"
)

func (db *DB) ListUpstreams(ctx context.Context) ([]upstream.Upstream, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select id, adapter, base_url, credential, coalesce(catalog_key, ''),
		options, limits, free, enabled from upstreams order by id`)
	return collect(rows, err, func(r *sql.Rows) (u upstream.Upstream, err error) {
		var options, limits string
		if err := r.Scan(&u.ID, &u.Adapter, &u.BaseURL, &u.Credential, &u.CatalogKey, &options, &limits, &u.Free, &u.Enabled); err != nil {
			return u, err
		}
		if err := json.Unmarshal([]byte(options), &u.Options); err != nil {
			return u, fmt.Errorf("upstream %s options: %w", u.ID, err)
		}
		if err := json.Unmarshal([]byte(limits), &u.Limits); err != nil {
			return u, fmt.Errorf("upstream %s limits: %w", u.ID, err)
		}
		return u, nil
	})
}

func (db *DB) PutUpstream(ctx context.Context, u upstream.Upstream) error {
	options, err := json.Marshal(u.Options)
	if err != nil {
		return err
	}
	limits, err := json.Marshal(u.Limits)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `
		insert into upstreams (id, adapter, base_url, credential, catalog_key, options, limits, free, enabled, updated_at)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do update set adapter = excluded.adapter, base_url = excluded.base_url,
			credential = excluded.credential, catalog_key = excluded.catalog_key, options = excluded.options,
			limits = excluded.limits, free = excluded.free, enabled = excluded.enabled, updated_at = excluded.updated_at`,
		u.ID, u.Adapter, u.BaseURL, u.Credential, sqlNull(u.CatalogKey), string(options), string(limits), u.Free, u.Enabled, stamp(time.Now()))
	return err
}

func (db *DB) SetUpstreamEnabled(ctx context.Context, id string, enabled bool) error {
	return affected(db.q(ctx).ExecContext(ctx, `update upstreams set enabled = ?, updated_at = ? where id = ?`, enabled, stamp(time.Now()), id))
}

func (db *DB) SeedUpstreams(ctx context.Context, ups []upstream.Upstream) (int, error) {
	return db.seed(ctx, "upstreams", len(ups), func(ctx context.Context, i int) error { return db.PutUpstream(ctx, ups[i]) })
}

func (db *DB) UpstreamModels(ctx context.Context) (map[string][]catalog.Explicit, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select upstream_id, public_model, upstream_model, details
		from upstream_models order by upstream_id, public_model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]catalog.Explicit{}
	for rows.Next() {
		var up, model, upstreamModel, details string
		if err := rows.Scan(&up, &model, &upstreamModel, &details); err != nil {
			return nil, err
		}
		var e catalog.Explicit
		if err := json.Unmarshal([]byte(details), &e); err != nil {
			return nil, fmt.Errorf("upstream %s model %s: %w", up, model, err)
		}
		e.Model, e.UpstreamModel = catalog.ModelID(model), upstreamModel // the columns are the truth
		out[up] = append(out[up], e)
	}
	return out, rows.Err()
}

func (db *DB) PutUpstreamModel(ctx context.Context, upstreamID string, e catalog.Explicit, by string) error {
	details, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into upstream_models (upstream_id, public_model, upstream_model, details, updated_by, updated_at)
		values (?, ?, ?, ?, ?, ?)
		on conflict (upstream_id, public_model) do update set upstream_model = excluded.upstream_model,
			details = excluded.details, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		upstreamID, string(e.Model), e.UpstreamModel, string(details), sqlNull(by), stamp(time.Now()))
	return err
}

func (db *DB) DeleteUpstreamModel(ctx context.Context, upstreamID string, model catalog.ModelID) error {
	return affected(db.q(ctx).ExecContext(ctx, `delete from upstream_models where upstream_id = ? and public_model = ?`, upstreamID, string(model)))
}
