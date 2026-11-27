package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/catalog"
)

// UpstreamModels are every upstream's explicit models, by upstream id, in
// public-id order.
func (db *DB) UpstreamModels(ctx context.Context) (map[string][]catalog.Explicit, error) {
	rows, err := db.q(ctx).Query(ctx, `select upstream_id, public_model, upstream_model, details
		from upstream_models order by upstream_id, public_model`)
	if err != nil {
		return nil, err
	}
	out := map[string][]catalog.Explicit{}
	var up string
	var e catalog.Explicit
	var details []byte
	_, err = pgx.ForEachRow(rows, []any{&up, &e.Model, &e.UpstreamModel, &details}, func() error {
		row := catalog.Explicit{}
		if err := json.Unmarshal(details, &row); err != nil {
			return fmt.Errorf("upstream %s model %s: %w", up, e.Model, err)
		}
		row.Model, row.UpstreamModel = e.Model, e.UpstreamModel // the columns are the truth
		out[up] = append(out[up], row)
		return nil
	})
	return out, err
}

// PutUpstreamModel adds or replaces one explicit model of an upstream.
func (db *DB) PutUpstreamModel(ctx context.Context, upstreamID string, e catalog.Explicit, by string) error {
	details, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).Exec(ctx, `insert into upstream_models (upstream_id, public_model, upstream_model, details, updated_by)
		values ($1, $2, $3, $4, nullif($5, ''))
		on conflict (upstream_id, public_model) do update set upstream_model = excluded.upstream_model,
			details = excluded.details, updated_by = excluded.updated_by, updated_at = now()`,
		upstreamID, string(e.Model), e.UpstreamModel, details, by)
	return err
}

// DeleteUpstreamModel removes one explicit model of an upstream.
func (db *DB) DeleteUpstreamModel(ctx context.Context, upstreamID string, model catalog.ModelID) error {
	tag, err := db.q(ctx).Exec(ctx, `delete from upstream_models where upstream_id = $1 and public_model = $2`, upstreamID, string(model))
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return notFound(err)
}
