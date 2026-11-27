-- Models an upstream serves that models.dev doesn't list for it: prox,
-- ollama, a custom gateway (catalog.Explicit). details holds the optional
-- name, price, caps and limits; the ids are columns so one upstream can't
-- map a public model twice.
create table upstream_models (
  upstream_id     text not null references upstreams(id) on delete cascade,
  public_model    text not null,
  upstream_model  text not null,
  details         jsonb not null default '{}',
  updated_by      text,
  updated_at      timestamptz not null default now(),
  primary key (upstream_id, public_model)
);
create trigger upstream_models_changed after insert or update or delete on upstream_models
  for each statement execute function helm_config_changed();
