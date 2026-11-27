package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"strconv"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

func (db *DB) UsageDays(ctx context.Context, from, to time.Time) ([]storage.UsageDay, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select day, tenant_prefix, policy, model, upstream, requests, attempts,
			input_tokens, output_tokens, cost_micro_usd
		from usage_daily where day between ? and ? order by day desc, cost_micro_usd desc`,
		from.UTC().Format(dayLayout), to.UTC().Format(dayLayout))
	return collect(rows, err, func(r *sql.Rows) (d storage.UsageDay, err error) {
		return d, r.Scan(at(&d.Day), &d.TenantPrefix, &d.Policy, &d.Model, &d.Upstream, &d.Requests, &d.Attempts,
			&d.InputTokens, &d.OutputTokens, &d.CostMicroUSD)
	})
}

func (db *DB) SpendSince(ctx context.Context, from time.Time) ([]storage.UpstreamSpend, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select upstream, sum(requests), sum(cost_micro_usd)
		from usage_daily where day >= ? group by upstream order by upstream`, from.UTC().Format(dayLayout))
	return collect(rows, err, func(r *sql.Rows) (s storage.UpstreamSpend, err error) {
		return s, r.Scan(&s.Upstream, &s.Requests, &s.CostMicroUSD)
	})
}

// RecentUsage lists the newest attempts matching f. The WHERE names only
// the filters given, so each can use its index.
func (db *DB) RecentUsage(ctx context.Context, f storage.UsageFilter) ([]storage.UsageEvent, error) {
	where, args := whereOf(f)
	rows, err := db.q(ctx).QueryContext(ctx, `select request_id, attempt, final, caller, tenant, policy, model, endpoint,
			status, coalesce(error_class, ''), input_tokens, output_tokens, cost_micro_usd,
			reported_cost_micro_usd, ttft_ms, duration_ms, created_at
		from usage_events`+where+` order by created_at desc, attempt desc limit ?`,
		append(args, storage.UsageLimit(f.Limit))...)
	return collect(rows, err, func(r *sql.Rows) (e storage.UsageEvent, err error) {
		var reported, ttft sql.Null[int64]
		err = r.Scan(&e.RequestID, &e.Attempt, &e.Final, &e.Caller, &e.Tenant, &e.Policy, &e.Model, &e.Endpoint,
			&e.Status, &e.ErrorClass, &e.InputTokens, &e.OutputTokens, &e.CostMicroUSD,
			&reported, &ttft, &e.DurationMs, at(&e.CreatedAt))
		if reported.Valid {
			e.ReportedCost = &reported.V
		}
		if ttft.Valid {
			ms := int(ttft.V)
			e.TTFTms = &ms
		}
		return e, err
	})
}

// maxRune follows every tenant that starts with a prefix, so
// [prefix, prefix+maxRune) is exactly those tenants — a literal prefix
// match that uses the index, where LIKE would treat _ and % as wildcards
// (and ignore case).
const maxRune = "\U0010FFFF"

// whereOf is the filter as SQL and its arguments; values are always
// parameters, never spliced in.
func whereOf(f storage.UsageFilter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, vs ...any) {
		conds = append(conds, cond)
		args = append(args, vs...)
	}
	if f.Tenant != "" {
		add("tenant >= ? and tenant < ?", f.Tenant, f.Tenant+maxRune)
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

func (db *DB) UsageLive(ctx context.Context, since, now time.Time) ([]storage.UpstreamLive, error) {
	type minute struct {
		upstream         string
		attempts, errors int64
		ttft             string
	}
	rows, err := db.q(ctx).QueryContext(ctx, `select upstream, attempts, errors, ttft from usage_minute where minute >= ?`, stamp(since))
	found, err := collect(rows, err, func(r *sql.Rows) (m minute, err error) {
		return m, r.Scan(&m.upstream, &m.attempts, &m.errors, &m.ttft)
	})
	if err != nil {
		return nil, err
	}
	sums := storage.LiveSums{}
	for _, m := range found {
		buckets, err := bucketsOf(m.ttft)
		if err != nil {
			return nil, err
		}
		sums.Add(m.upstream, m.attempts, m.errors, buckets)
	}
	return sums.Rows(now.Sub(since).Minutes()), nil
}

// bucketsOf reads a ttft column, {"<bucket>": n}.
func bucketsOf(raw string) (map[int]int64, error) {
	var byKey map[string]int64
	if err := json.Unmarshal([]byte(raw), &byKey); err != nil {
		return nil, err
	}
	out := make(map[int]int64, len(byKey))
	for k, n := range byKey {
		b, err := strconv.Atoi(k)
		if err != nil {
			return nil, err
		}
		out[b] = n
	}
	return out, nil
}
