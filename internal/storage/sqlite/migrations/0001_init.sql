-- helm's whole schema for SQLite: the same tables as the Postgres
-- adapter's migrations, as SQLite spells them. Times are UTC text in one
-- fixed width (2006-01-02T15:04:05.000000Z), so text order is time order;
-- JSON is text, kept exactly as written.

create table upstreams (
  id           text primary key,
  adapter      text not null,
  base_url     text not null,
  credential   text not null,
  catalog_key  text,
  options      text not null default '{}',
  limits       text not null default '{}',
  free         integer not null default 0,
  enabled      integer not null default 1,
  updated_at   text not null
);

create table upstream_models (
  upstream_id     text not null references upstreams (id) on delete cascade,
  public_model    text not null,
  upstream_model  text not null,
  details         text not null default '{}',
  updated_by      text,
  updated_at      text not null,
  primary key (upstream_id, public_model)
);

create table credentials (
  upstream_id  text primary key references upstreams (id),
  sealed       text not null,
  last4        text not null,
  set_by       text,
  set_at       text not null
);

-- Every edit is a new version; the head is the one serving.
create table policies (
  name        text not null,
  version     integer not null,
  body        text not null,
  note        text not null default '',
  created_by  text,
  created_at  text not null,
  primary key (name, version)
);
create trigger policies_no_update before update on policies
  begin select raise(abort, 'policies is append-only'); end;
create trigger policies_no_delete before delete on policies
  begin select raise(abort, 'policies is append-only'); end;

create table policy_heads (
  name     text primary key,
  version  integer not null,
  foreign key (name, version) references policies (name, version)
);

create table callers (
  id       text primary key,
  ceiling  text not null
);
create table caller_secrets (
  caller_id   text not null references callers (id) on delete cascade,
  n           integer not null check (n in (1, 2)),
  hash        blob not null unique check (length(hash) = 32),
  created_at  text not null,
  primary key (caller_id, n)
);

create table catalog_overrides (
  key         text primary key,
  patch       text not null,
  note        text not null default '',
  updated_by  text,
  updated_at  text not null
);

create table inline_policies (
  hash        text primary key,
  caller_id   text not null,
  label       text not null,
  body        text not null,
  first_seen  text not null,
  last_seen   text not null
);

-- Operators (docs/helm/operators.md).
create table operators (
  id              text primary key,
  email           text not null unique,
  role            text not null check (role in ('viewer', 'operator', 'admin', 'owner')),
  password_hash   text not null default '',
  totp_secret     text not null default '',
  totp_confirmed  integer not null default 0,
  totp_last_step  integer not null default 0,
  active          integer not null default 0,
  failed_logins   integer not null default 0,
  failed_since    text not null,
  locked_until    text not null,
  created_at      text not null,
  last_active_at  text not null
);
create table operator_recovery_codes (
  operator_id  text not null references operators (id),
  code_hash    text not null,
  primary key (operator_id, code_hash)
);
create table operator_invites (
  secret_hash  text primary key,
  email        text not null,
  role         text not null,
  invited_by   text,
  expires_at   text not null,
  used         integer not null default 0
);
create table operator_sessions (
  id             text primary key,
  secret_hash    text not null unique,
  operator_id    text not null references operators (id),
  csrf           text not null,
  ip             text not null default '',
  user_agent     text not null default '',
  created_at     text not null,
  last_seen_at   text not null,
  stepped_up_at  text not null,
  revoked        integer not null default 0
);
create index operator_sessions_operator on operator_sessions (operator_id);
create table operator_tokens (
  id            text primary key,
  secret_hash   text not null unique,
  operator_id   text not null references operators (id),
  name          text not null,
  last4         text not null,
  role          text not null,
  step_up       integer not null default 0,
  created_at    text not null,
  expires_at    text not null,
  last_used_at  text not null,
  revoked       integer not null default 0
);
create index operator_tokens_operator on operator_tokens (operator_id);

create table audit_log (
  id           integer primary key autoincrement,
  at           text not null,
  operator_id  text,
  token_id     text,
  ip           text not null default '',
  user_agent   text not null default '',
  action       text not null,
  target       text not null default '',
  before       text,
  after        text,
  request_id   text not null default ''
);
create index audit_log_at on audit_log (at);
create index audit_log_target on audit_log (target, at);
create trigger audit_log_no_update before update on audit_log
  begin select raise(abort, 'audit_log is append-only'); end;
create trigger audit_log_no_delete before delete on audit_log
  begin select raise(abort, 'audit_log is append-only'); end;

-- One row per attempt (docs/helm/usage.md); never read for totals.
create table usage_events (
  id                      text primary key,
  request_id              text not null,
  attempt                 integer not null,
  final                   integer not null,
  caller                  text not null,
  tenant                  text not null,
  policy                  text not null,
  policy_version          integer,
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
  input_tokens            integer not null default 0,
  output_tokens           integer not null default 0,
  cached_input_tokens     integer not null default 0,
  cache_write_tokens      integer not null default 0,
  reasoning_tokens        integer not null default 0,
  cost_micro_usd          integer not null default 0,
  reported_cost_micro_usd integer,
  ttft_ms                 integer,
  duration_ms             integer not null,
  created_at              text not null
);
create index usage_events_request on usage_events (request_id);
create index usage_events_created on usage_events (created_at);
create index usage_events_tenant on usage_events (tenant, created_at);
create index usage_events_upstream on usage_events (upstream, created_at);

-- Totals kept up as events are written; the dashboard reads only these.
create table usage_daily (
  day                 text not null,
  tenant_prefix       text not null,
  policy              text not null,
  model               text not null,
  upstream            text not null,
  requests            integer not null default 0,
  attempts            integer not null default 0,
  errors              text not null default '{}',
  input_tokens        integer not null default 0,
  output_tokens       integer not null default 0,
  cached_input_tokens integer not null default 0,
  reasoning_tokens    integer not null default 0,
  cost_micro_usd      integer not null default 0,
  primary key (day, tenant_prefix, policy, model, upstream)
);
create table usage_minute (
  minute    text not null,
  upstream  text not null,
  attempts  integer not null default 0,
  errors    integer not null default 0,
  ttft      text not null default '{}',
  primary key (minute, upstream)
);
