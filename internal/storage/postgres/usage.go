package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/usage"
)

// insertUsage stores a batch and rolls up only the rows it really
// inserted — per day into usage_daily, per minute into usage_minute — so a
// replayed batch (some ids already in) counts nothing twice and no read
// ever aggregates raw events. The batch travels as one JSON array; $2 is
// storage.TTFTBounds.
const insertUsage = `
with incoming as (
  select * from jsonb_to_recordset($1::jsonb) as e(
    id uuid, "requestId" text, attempt int, final boolean, caller text, tenant text,
    policy text, "policyVersion" bigint, "policyHash" text, model text, "servedModel" text,
    upstream text, endpoint text, "upstreamModel" text, surface text, status text,
    "errorClass" text, "errorMsg" text, "createdAt" timestamptz,
    "inputTokens" bigint, "outputTokens" bigint, "cachedInputTokens" bigint,
    "cacheWriteTokens" bigint, "reasoningTokens" bigint, "costMicroUsd" bigint,
    "reportedCostMicroUsd" bigint, "ttftMs" int, "durationMs" int)
), inserted as (
  insert into usage_events (
    id, request_id, attempt, final, caller, tenant, policy, policy_version, policy_hash,
    model, served_model, upstream, endpoint, upstream_model, surface, status,
    error_class, error_msg, input_tokens, output_tokens, cached_input_tokens,
    cache_write_tokens, reasoning_tokens, cost_micro_usd, reported_cost_micro_usd,
    ttft_ms, duration_ms, created_at)
  select id, "requestId", attempt, final, caller, tenant, policy, nullif("policyVersion", 0), nullif("policyHash", ''),
    model, "servedModel", upstream, endpoint, "upstreamModel", surface, status,
    nullif("errorClass", ''), nullif("errorMsg", ''), "inputTokens", "outputTokens", "cachedInputTokens",
    "cacheWriteTokens", "reasoningTokens", "costMicroUsd", "reportedCostMicroUsd",
    nullif("ttftMs", 0), "durationMs", "createdAt"
  from incoming
  on conflict (id, created_at) do nothing
  returning *
), keyed as (
  select (created_at at time zone 'UTC')::date as day, split_part(tenant, ':', 1) as tenant_prefix,
    policy, served_model as model, upstream, final, error_class,
    input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, cost_micro_usd
  from inserted
), errors as (
  select day, tenant_prefix, policy, model, upstream, jsonb_object_agg(error_class, n) as errors
  from (select day, tenant_prefix, policy, model, upstream, error_class, count(*) as n
        from keyed where error_class is not null group by 1, 2, 3, 4, 5, 6) by_class
  group by 1, 2, 3, 4, 5
), ttft as (
  select date_trunc('minute', created_at) as minute, upstream, width_bucket(ttft_ms, $2::int[])::text as bucket, count(*) as n
  from inserted where ttft_ms is not null group by 1, 2, 3
), ttft_maps as (
  select minute, upstream, jsonb_object_agg(bucket, n) as ttft from ttft group by 1, 2
), minute_totals as (
  select date_trunc('minute', created_at) as minute, upstream,
    count(*) as attempts, count(*) filter (where error_class is not null) as errors
  from inserted group by 1, 2
), minutes as (
  insert into usage_minute (minute, upstream, attempts, errors, ttft)
  select m.minute, m.upstream, m.attempts, m.errors, coalesce(t.ttft, '{}')
  from minute_totals m left join ttft_maps t using (minute, upstream)
  on conflict (minute, upstream) do update set
    attempts = usage_minute.attempts + excluded.attempts,
    errors   = usage_minute.errors + excluded.errors,
    ttft     = helm_add_counts(usage_minute.ttft, excluded.ttft)
)
insert into usage_daily (day, tenant_prefix, policy, model, upstream, requests, attempts, errors,
  input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, cost_micro_usd)
select k.day, k.tenant_prefix, k.policy, k.model, k.upstream,
  count(*) filter (where k.final), count(*), coalesce(e.errors, '{}'),
  sum(k.input_tokens), sum(k.output_tokens), sum(k.cached_input_tokens),
  sum(k.reasoning_tokens), sum(k.cost_micro_usd)
from keyed k left join errors e using (day, tenant_prefix, policy, model, upstream)
group by 1, 2, 3, 4, 5, e.errors
on conflict (day, tenant_prefix, policy, model, upstream) do update set
  requests            = usage_daily.requests + excluded.requests,
  attempts            = usage_daily.attempts + excluded.attempts,
  errors              = helm_add_counts(usage_daily.errors, excluded.errors),
  input_tokens        = usage_daily.input_tokens + excluded.input_tokens,
  output_tokens       = usage_daily.output_tokens + excluded.output_tokens,
  cached_input_tokens = usage_daily.cached_input_tokens + excluded.cached_input_tokens,
  reasoning_tokens    = usage_daily.reasoning_tokens + excluded.reasoning_tokens,
  cost_micro_usd      = usage_daily.cost_micro_usd + excluded.cost_micro_usd`

// InsertUsage implements usage.Store.
func (db *DB) InsertUsage(ctx context.Context, events []usage.Event) error {
	batch, err := json.Marshal(events)
	if err != nil {
		return err
	}
	_, err = db.pool.Exec(ctx, insertUsage, batch, storage.TTFTBounds)
	return err
}

// Upkeep makes the coming usage partitions and drops old per-minute
// totals; helm runs it at boot and daily.
func (db *DB) Upkeep(ctx context.Context, now time.Time) error {
	if err := db.EnsurePartitions(ctx, now); err != nil {
		return err
	}
	return db.PruneMinutes(ctx, now)
}

// EnsurePartitions makes this month's and next month's usage partitions,
// so the default partition stays empty (a month can't be split off a
// default that already holds its rows).
func (db *DB) EnsurePartitions(ctx context.Context, now time.Time) error {
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for range 2 {
		next := month.AddDate(0, 1, 0)
		sql := fmt.Sprintf(`create table if not exists usage_events_%s partition of usage_events
			for values from ('%s') to ('%s')`, month.Format("2006_01"), month.Format(time.DateOnly), next.Format(time.DateOnly))
		if _, err := db.pool.Exec(ctx, sql); err != nil {
			return fmt.Errorf("usage partition %s: %w", month.Format("2006-01"), err)
		}
		month = next
	}
	return nil
}
