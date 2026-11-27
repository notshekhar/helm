package postgres

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/notshekhar/helm/internal/storage"
)

// What the dashboard reads of usage: daily rollups for totals, and the
// newest raw attempts for looking into one request.

// UsageDays are the rollups from one day to another, both included.
func (db *DB) UsageDays(ctx context.Context, from, to time.Time) ([]storage.UsageDay, error) {
	rows, err := db.q(ctx).Query(ctx, `select day, tenant_prefix, policy, model, upstream, requests, attempts,
			input_tokens, output_tokens, cost_micro_usd
		from usage_daily where day between $1::date and $2::date
		order by day desc, cost_micro_usd desc`, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storage.UsageDay, error) {
		var d storage.UsageDay
		err := row.Scan(&d.Day, &d.TenantPrefix, &d.Policy, &d.Model, &d.Upstream, &d.Requests, &d.Attempts,
			&d.InputTokens, &d.OutputTokens, &d.CostMicroUSD)
		return d, err
	})
}

// SpendSince sums usage_daily per upstream from a day on.
func (db *DB) SpendSince(ctx context.Context, from time.Time) ([]storage.UpstreamSpend, error) {
	rows, err := db.q(ctx).Query(ctx, `select upstream, sum(requests), sum(cost_micro_usd)
		from usage_daily where day >= $1::date group by upstream order by upstream`, from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storage.UpstreamSpend, error) {
		var s storage.UpstreamSpend
		return s, row.Scan(&s.Upstream, &s.Requests, &s.CostMicroUSD)
	})
}

// RecentUsage lists the newest attempts matching f. The WHERE names only
// the filters given, so each one can use its index; a catch-all form
// ("$1 is empty or tenant matches $1") would plan for none.
func (db *DB) RecentUsage(ctx context.Context, f storage.UsageFilter) ([]storage.UsageEvent, error) {
	where, args := whereOf(f)
	args = append(args, storage.UsageLimit(f.Limit))
	rows, err := db.q(ctx).Query(ctx, `select request_id, attempt, final, caller, tenant, policy, model, endpoint,
			status, coalesce(error_class, ''), input_tokens, output_tokens, cost_micro_usd,
			reported_cost_micro_usd, ttft_ms, duration_ms, created_at
		from usage_events`+where+`
		order by created_at desc, attempt desc limit $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storage.UsageEvent, error) {
		var e storage.UsageEvent
		err := row.Scan(&e.RequestID, &e.Attempt, &e.Final, &e.Caller, &e.Tenant, &e.Policy, &e.Model, &e.Endpoint,
			&e.Status, &e.ErrorClass, &e.InputTokens, &e.OutputTokens, &e.CostMicroUSD,
			&e.ReportedCost, &e.TTFTms, &e.DurationMs, &e.CreatedAt)
		return e, err
	})
}

// whereOf is the filter as SQL and its arguments; values are always
// parameters, never spliced in.
func whereOf(f storage.UsageFilter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.Tenant != "" {
		add("tenant like ?", likePrefix.Replace(f.Tenant)+"%")
	}
	if f.Upstream != "" {
		add("upstream = ?", f.Upstream)
	}
	if f.Model != "" {
		add("model = ?", f.Model)
	}
	if f.Status != "" {
		add("status = ?", f.Status)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " where " + strings.Join(conds, " and "), args
}

// likePrefix escapes LIKE's wildcards, so a tenant is matched literally.
var likePrefix = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
