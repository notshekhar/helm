# helm

The internal model router: the one service that talks to model providers.
Our backends (oboe, later the market) name a model; helm decides which
provider serves it, by routing policies, and reports usage and cost.

Status: H0–H10 built (routing, usage, the TypeScript client, the
OpenAI-compatible surface, operators and the dashboard, more upstreams).
Design and milestones: `notshekhar/docs/helm`.

## Run it

Nothing to install first:

```sh
helm start
```

That's all. It uses a local Postgres if one answers on `localhost:5432`
(and creates the `helm` database there), and otherwise a SQLite file,
`~/.helm/helm.db`. On the first run it sets the database up and prints a link to the dashboard where you pick your password. Then do
everything else on the dashboard:

- **Upstreams → Set key**: paste a provider key (OpenRouter, Vercel, …).
  Upstreams without a key are skipped, not an error.
- **Callers → New secret**: the secret oboe (or another backend) sends.

Settings go in `~/.helm/.env` (a real environment variable wins over it).
None is required:

| variable | default | meaning |
|---|---|---|
| `HELM_DATABASE_URL` | local Postgres, else `sqlite://~/.helm/helm.db` | helm's own database (`postgres://…` or `sqlite://…`); created if missing. Switching starts fresh: nothing is copied |
| `HELM_API_ADDR` / `HELM_ADMIN_ADDR` | `127.0.0.1:7300` / `127.0.0.1:7301` | the API, and the admin API + dashboard |
| `HELM_OWNER_EMAIL` | `admin@helm.local` | the first owner's sign-in |
| `OPENROUTER_API_KEY`, `AI_GATEWAY_API_KEY`, `GROQ_API_KEY`, `INCEPTION_API_KEY` | — | provider keys, if you'd rather not set them on the dashboard |
| `HELM_KEK` | `~/.helm/kek`, made on first run | encrypts the provider keys stored in the database. **Back it up**: without it they can't be opened |
| `HELM_CALLER_SECRETS` | — | extra caller secrets, `id:<sha256 hex>,…` (`helm caller-secret <id>` makes one) |
| `HELM_DATA_DIR` | `~/.helm` | where the last good catalog is cached |
| `HELM_CATALOG_REFRESH` | `24h` | how often to refetch models.dev; `0` = never |
| `HELM_DRAIN_TIMEOUT` | `60s` | how long shutdown waits for requests in flight |
| `HELM_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `HELM_HOME` | `~/.helm` | where `.env`, `kek` and the cache live |

A call, once a key and a caller secret are set:

```sh
curl -N localhost:7300/v1/chat/completions -H "Authorization: Bearer $SECRET" \
  -H "x-helm-tenant: oboe:user:1" -H "x-helm-policy: default" \
  -d '{"model": "anthropic/claude-sonnet-5-5", "stream": true,
       "messages": [{"role": "user", "content": "hi"}]}'
```

### In production

`helm serve` is the strict form for a deploy: it sets nothing up, reads
only the environment (and `~/.helm/.env`), logs JSON, and wants the schema
already migrated (`helm migrate`) and `HELM_KEK` given explicitly — a
container making its own key on boot would lose the stored keys on the
next deploy. `helm admin create-owner <email>` makes the first owner's
setup link there.

## Develop

```sh
CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...
# rewrite the golden stream fixture after a deliberate wire change:
HELM_UPDATE_GOLDEN=1 CGO_ENABLED=0 go test ./internal/server
# store tests against Postgres (a throwaway database — they wipe it):
HELM_TEST_DATABASE_URL=postgres://… go test ./internal/storage/... ./cmd/helm   # cmd/helm runs the real binary
# one real OpenRouter call (fractions of a cent), computed vs reported cost:
HELM_LIVE_OPENROUTER_KEY=sk-or-… CGO_ENABLED=0 go test -run Live ./internal/route
# @helm/client: typecheck + its own tests (Go's TestTypeScriptClient also
# runs it against the real server once node_modules exists)
cd clients/ts && bun install && bun run test
cd dashboard && bun install && bun run build   # writes internal/dashboard/dist, which is committed
HELM_TEST_DATABASE_URL=postgres://… bun test     # (in dashboard/) the built page, real helm, headless Chrome
```

## Layout

```
cmd/helm/          subcommands: serve, migrate, caller-secret, catalog fetch, version
internal/ai/       the model layer: providers, streaming, tools (pigo, kept in-tree)
internal/config/   environment → Config, checked once at boot
internal/caller/   caller secrets → caller id; ceilings
internal/server/   HTTP: listeners, middleware, health, shutdown
internal/storage/  the database contract: Store interface, driver registry, record types
  postgres/       the Postgres adapter: migrations, config tables, operators, usage, LISTEN
  sqlite/         the SQLite adapter (pure Go): `helm start`'s fallback, one process per file
  storagetest/    the conformance suite every adapter must pass
internal/upstream/ upstream definitions + the starting seed
internal/operator/ people: roles, argon2id, TOTP, sessions, tokens, lockout
internal/admin/    /admin/* — one route table (permission, step-up, audit action)
internal/dashboard/ the operators' console: the embedded build of dashboard/
internal/audit/    the append-only audit log
internal/secret/   envelope encryption of stored keys, KEK rotation
internal/catalog/  models.dev → public model ids, endpoints, prices
internal/snapshot/ catalog, upstreams, policies, ceilings, caller secrets — checked, then swapped
internal/reload/   rebuilds the snapshot from Postgres: boot, admin edits, NOTIFY
internal/wire/     native wire v1 JSON ⇄ ai types
internal/wire/openai/ OpenAI chat completions ⇄ ai types
internal/route/    policy → candidates → attempt loop; error classes
internal/policy/   policy format, validation, plans, seeds, inline cache
internal/health/   per-endpoint cooldowns, circuit breaker, time to first token
internal/limit/    per-upstream concurrency, rpm and tpm
internal/usage/    usage events, the batch writer, spill + replay
internal/match/    globs and price caps shared by policies and ceilings
internal/lru/      the inline-policy cache and sticky conversations
internal/adapter/  upstream → ai provider; credentials
internal/cost/     tokens × price → micro-dollars
internal/download/ file URLs from prompts, never into private networks
clients/ts/        @helm/client — the AI SDK provider products call helm with
testdata/wire/     golden fixtures shared with the TypeScript client
testdata/policies/ oboe-chat v1, and inline-policy hashes pinned for both sides
testdata/oboe/     every model id oboe has stored, per backend
```

`internal/ai` is the model layer (providers, streaming, tools), a copy of
pigo kept inside helm the way pi keeps its own; helm has no outside Go
dependency on it.

`internal/catalog/data/models.dev.json.gz` is the built-in catalog;
refresh it with `go run ./cmd/helm catalog fetch internal/catalog/data/models.dev.json.gz`.
