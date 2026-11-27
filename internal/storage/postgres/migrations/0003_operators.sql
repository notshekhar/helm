-- The people who run helm, how they sign in, what they did, and the
-- provider keys they stored (docs/helm/operators.md).

create table operators (
  id              text primary key,
  email           text not null unique,
  role            text not null check (role in ('viewer', 'operator', 'admin', 'owner')),
  password_hash   text not null default '',
  totp_secret     text not null default '',
  totp_confirmed  boolean not null default false,
  totp_last_step  bigint not null default 0,
  active          boolean not null default false,
  failed_logins   int not null default 0,
  failed_since    timestamptz not null default 'epoch',
  locked_until    timestamptz not null default 'epoch',
  created_at      timestamptz not null default now(),
  last_active_at  timestamptz not null default 'epoch'
);

-- Hashes only; each row is used once and then deleted.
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
  expires_at   timestamptz not null,
  used         boolean not null default false
);

create table operator_sessions (
  id             text primary key,
  secret_hash    text not null unique,
  operator_id    text not null references operators (id),
  csrf           text not null,
  ip             text not null default '',
  user_agent     text not null default '',
  created_at     timestamptz not null,
  last_seen_at   timestamptz not null,
  stepped_up_at  timestamptz not null,
  revoked        boolean not null default false
);
create index on operator_sessions (operator_id);

create table operator_tokens (
  id            text primary key,
  secret_hash   text not null unique,
  operator_id   text not null references operators (id),
  name          text not null,
  last4         text not null,
  role          text not null,
  step_up       boolean not null default false,
  created_at    timestamptz not null,
  expires_at    timestamptz not null,
  last_used_at  timestamptz not null default 'epoch',
  revoked       boolean not null default false
);
create index on operator_tokens (operator_id);

-- One row per mutating admin request, written in the same transaction as
-- the change. before/after are redacted before they get here.
create table audit_log (
  id           bigint generated always as identity primary key,
  at           timestamptz not null default now(),
  operator_id  text,
  token_id     text,
  ip           text not null default '',
  user_agent   text not null default '',
  action       text not null,
  target       text not null default '',
  before       jsonb,
  after        jsonb,
  request_id   text not null default ''
);
create index on audit_log (at);
create index on audit_log (operator_id, at);
create index on audit_log (target, at);

-- Append-only whatever the database role may do: no API edits the log,
-- and neither does a stray UPDATE.
create function helm_audit_append_only() returns trigger
language plpgsql as $$
begin
  raise exception 'audit_log is append-only';
end $$;
create trigger audit_log_append_only before update or delete on audit_log
  for each statement execute function helm_audit_append_only();

-- Provider keys, sealed by internal/secret. Never returned by any API.
create table credentials (
  upstream_id  text primary key references upstreams (id),
  sealed       text not null,
  last4        text not null,
  set_by       text,
  set_at       timestamptz not null default now()
);
