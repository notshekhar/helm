-- Named policies: every edit is a new version, never an update, so any
-- earlier one can be rolled back to. The head is the version serving.
create table policies (
  name        text not null,
  version     bigint not null,
  body        json not null, -- json, not jsonb: kept as written, key order and all
  note        text not null default '',
  created_by  text,
  created_at  timestamptz not null default now(),
  primary key (name, version)
);
create function helm_append_only() returns trigger
language plpgsql as $$
begin
  raise exception '% is append-only', tg_table_name;
end $$;
create trigger policies_append_only before update or delete on policies
  for each statement execute function helm_append_only();

create table policy_heads (
  name        text primary key,
  version     bigint not null,
  updated_at  timestamptz not null default now(),
  foreign key (name, version) references policies (name, version)
);

-- Our backends that call helm, the most each may use, and their secrets
-- (sha256 only). Two slots per caller, so a new secret goes live before
-- the old one is removed.
create table callers (
  id          text primary key,
  ceiling     jsonb not null,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);
create table caller_secrets (
  caller_id   text not null references callers (id) on delete cascade,
  n           int not null check (n in (1, 2)),
  hash        bytea not null unique check (length(hash) = 32),
  created_at  timestamptz not null default now(),
  primary key (caller_id, n)
);

-- Any change to what the snapshot is built from tells every helm
-- instance listening to rebuild (docs/helm/storage.md#change-notification).
create function helm_config_changed() returns trigger
language plpgsql as $$
begin
  perform pg_notify('helm_config', tg_table_name);
  return null;
end $$;

create trigger upstreams_changed after insert or update or delete on upstreams
  for each statement execute function helm_config_changed();
create trigger credentials_changed after insert or update or delete on credentials
  for each statement execute function helm_config_changed();
create trigger policy_heads_changed after insert or update or delete on policy_heads
  for each statement execute function helm_config_changed();
create trigger callers_changed after insert or update or delete on callers
  for each statement execute function helm_config_changed();
create trigger caller_secrets_changed after insert or update or delete on caller_secrets
  for each statement execute function helm_config_changed();
