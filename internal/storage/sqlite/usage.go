package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/usage"
)

// InsertUsage stores a batch and adds only the events really inserted to
// the daily and per-minute totals, in one transaction: a replayed batch
// counts nothing twice, and no read ever adds up raw events.
func (db *DB) InsertUsage(ctx context.Context, events []usage.Event) error {
	return db.Atomic(ctx, func(ctx context.Context) error {
		var fresh []usage.Event
		for _, e := range events {
			inserted, err := db.insertEvent(ctx, e)
			if err != nil {
				return err
			}
			if inserted {
				fresh = append(fresh, e)
			}
		}
		days, minutes := rollUp(fresh)
		for k, d := range days {
			if err := db.addDay(ctx, k, d); err != nil {
				return err
			}
		}
		for k, m := range minutes {
			if err := db.addMinute(ctx, k, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// insertEvent stores one attempt; false when its id is already stored.
func (db *DB) insertEvent(ctx context.Context, e usage.Event) (bool, error) {
	res, err := db.q(ctx).ExecContext(ctx, `insert into usage_events (
		id, request_id, attempt, final, caller, tenant, policy, policy_version, policy_hash,
		model, served_model, upstream, endpoint, upstream_model, surface, status,
		error_class, error_msg, input_tokens, output_tokens, cached_input_tokens,
		cache_write_tokens, reasoning_tokens, cost_micro_usd, reported_cost_micro_usd,
		ttft_ms, duration_ms, created_at)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do nothing`,
		e.ID, e.RequestID, e.Attempt, e.Final, e.Caller, e.Tenant, e.Policy, sqlNull(e.PolicyVersion), sqlNull(e.PolicyHash),
		e.Model, e.ServedModel, e.Upstream, e.Endpoint, e.UpstreamModel, e.Surface, e.Status,
		sqlNull(e.ErrorClass), sqlNull(e.ErrorMsg), e.InputTokens, e.OutputTokens, e.CachedInputTokens,
		e.CacheWriteTokens, e.ReasoningTokens, e.CostMicroUSD, e.ReportedCostMicroUSD,
		sqlNull(e.TTFTMs), e.DurationMs, stamp(e.CreatedAt))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// addDay adds one day's totals, merging its errors-by-class.
func (db *DB) addDay(ctx context.Context, k dayKey, d *dayTotals) error {
	stored, err := db.counts(ctx, `select errors from usage_daily
		where day = ? and tenant_prefix = ? and policy = ? and model = ? and upstream = ?`,
		k.day, k.tenantPrefix, k.policy, k.model, k.upstream)
	if err != nil {
		return err
	}
	errs, err := json.Marshal(addCounts(stored, d.errors), json.Deterministic(true))
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into usage_daily (day, tenant_prefix, policy, model, upstream,
			requests, attempts, errors, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, cost_micro_usd)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (day, tenant_prefix, policy, model, upstream) do update set
			requests = requests + excluded.requests, attempts = attempts + excluded.attempts,
			errors = excluded.errors, input_tokens = input_tokens + excluded.input_tokens,
			output_tokens = output_tokens + excluded.output_tokens,
			cached_input_tokens = cached_input_tokens + excluded.cached_input_tokens,
			reasoning_tokens = reasoning_tokens + excluded.reasoning_tokens,
			cost_micro_usd = cost_micro_usd + excluded.cost_micro_usd`,
		k.day, k.tenantPrefix, k.policy, k.model, k.upstream,
		d.requests, d.attempts, string(errs), d.input, d.output, d.cached, d.reasoning, d.cost)
	return err
}

// addMinute adds one minute's totals, merging its TTFT buckets.
func (db *DB) addMinute(ctx context.Context, k minuteKey, m *minuteTotals) error {
	stored, err := db.counts(ctx, `select ttft from usage_minute where minute = ? and upstream = ?`, k.minute, k.upstream)
	if err != nil {
		return err
	}
	ttft, err := json.Marshal(addCounts(stored, m.ttft), json.Deterministic(true))
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into usage_minute (minute, upstream, attempts, errors, ttft) values (?, ?, ?, ?, ?)
		on conflict (minute, upstream) do update set attempts = attempts + excluded.attempts,
			errors = errors + excluded.errors, ttft = excluded.ttft`,
		k.minute, k.upstream, m.attempts, m.errors, string(ttft))
	return err
}

// counts reads one {key: n} column; empty when there's no row yet.
func (db *DB) counts(ctx context.Context, query string, args ...any) (map[string]int64, error) {
	var raw string
	err := db.q(ctx).QueryRowContext(ctx, query, args...).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]int64
	return out, json.Unmarshal([]byte(raw), &out)
}

// Upkeep drops per-minute totals older than storage.MinuteRetention;
// SQLite has no partitions to make.
func (db *DB) Upkeep(ctx context.Context, now time.Time) error {
	_, err := db.q(ctx).ExecContext(ctx, `delete from usage_minute where minute < ?`, stamp(now.Add(-storage.MinuteRetention)))
	return err
}
