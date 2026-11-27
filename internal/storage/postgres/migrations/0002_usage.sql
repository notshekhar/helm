-- One row per attempt (docs/helm/usage.md). Monthly partitions are made
-- ahead of time by serve (store.EnsurePartitions); the default partition
-- only catches a row whose month wasn't made yet, so nothing is ever lost.
create table usage_events (
  id                      uuid not null,
  request_id              text not null,
  attempt                 int not null,
  final                   boolean not null,
  caller                  text not null,
  tenant                  text not null,
  policy                  text not null,
  policy_version          bigint,
  policy_hash             text,
  model                   text not null,
  served_model            text not null,
  upstream                text not null,
  endpoint                text not null,
  upstream_model          text not null,
  surface                 text not null,
  status                  text not null,
  error_class             text,
  error_msg               text,
  input_tokens            bigint not null default 0,
  output_tokens           bigint not null default 0,
  cached_input_tokens     bigint not null default 0,
  cache_write_tokens      bigint not null default 0,
  reasoning_tokens        bigint not null default 0,
  cost_micro_usd          bigint not null default 0,
  reported_cost_micro_usd bigint,
  ttft_ms                 int,
  duration_ms             int not null,
  created_at              timestamptz not null,
  primary key (id, created_at)
) partition by range (created_at);
create table usage_events_default partition of usage_events default;
create index on usage_events (request_id);
create index on usage_events (tenant, created_at);
create index on usage_events (upstream, created_at);

-- What the dashboard reads; never the raw events. By tenant prefix
-- ("oboe"), not tenant: per-user spend is the products' business.
create table usage_daily (
  day                 date not null,
  tenant_prefix       text not null,
  policy              text not null,
  model               text not null,
  upstream            text not null,
  requests            bigint not null default 0,
  attempts            bigint not null default 0,
  errors              jsonb not null default '{}',
  input_tokens        bigint not null default 0,
  output_tokens       bigint not null default 0,
  cached_input_tokens bigint not null default 0,
  reasoning_tokens    bigint not null default 0,
  cost_micro_usd      bigint not null default 0,
  primary key (day, tenant_prefix, policy, model, upstream)
);

-- helm_add_counts adds two {key: count} objects: the errors-by-class merge
-- in the rollup upsert.
create function helm_add_counts(a jsonb, b jsonb) returns jsonb
language sql immutable as $$
  select coalesce(jsonb_object_agg(k, coalesce((a->>k)::bigint, 0) + coalesce((b->>k)::bigint, 0)), '{}'::jsonb)
  from jsonb_object_keys(a || b) as k
$$;
