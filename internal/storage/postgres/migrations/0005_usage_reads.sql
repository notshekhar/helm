-- The dashboard's newest-first list of attempts. Without these it read
-- every row to find the latest 500: 164 ms at 3M rows, growing with the
-- table; with them, under 1 ms (measured 2026-11-25).
create index on usage_events (created_at desc);
create index on usage_events (tenant text_pattern_ops, created_at desc);

-- Live numbers per upstream — requests/min, error rate, time to first
-- token — kept up by the same statement that inserts the events, so the
-- overview never aggregates raw events. ttft counts attempts per bucket:
-- {"<bucket>": n}, buckets bounded by store.ttftBounds. Pruned after a
-- week: usage_daily holds the long view.
create table usage_minute (
  minute    timestamptz not null,
  upstream  text not null,
  attempts  bigint not null default 0,
  errors    bigint not null default 0,
  ttft      jsonb not null default '{}',
  primary key (minute, upstream)
);
