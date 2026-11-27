-- Provider accounts helm holds: one row per upstream (openrouter, vercel,
-- groq, inception, prox, …). Credentials are references, never keys.
create table upstreams (
  id           text primary key,
  adapter      text not null,
  base_url     text not null,
  credential   text not null,
  catalog_key  text,
  options      jsonb not null default '{}',
  limits       jsonb not null default '{}',
  free         boolean not null default false,
  enabled      boolean not null default true,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
