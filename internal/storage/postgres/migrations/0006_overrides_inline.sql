-- Fixes on top of models.dev (catalog.Overrides): key is vendor:…,
-- model:… or endpoint:…@…; patch is a catalog.Override.
create table catalog_overrides (
  key         text primary key,
  patch       jsonb not null,
  note        text not null default '',
  updated_by  text,
  updated_at  timestamptz not null default now()
);
create trigger catalog_overrides_changed after insert or update or delete on catalog_overrides
  for each statement execute function helm_config_changed();

-- Inline policies helm has seen, so an operator can see what products
-- send and promote one to a named policy. Written in the background,
-- never on a request's path.
create table inline_policies (
  hash        text primary key,              -- "sha256:<hex>"
  caller_id   text not null,
  label       text not null,                 -- the policy's own "name"
  body        json not null,                 -- as sent
  first_seen  timestamptz not null default now(),
  last_seen   timestamptz not null default now()
);
