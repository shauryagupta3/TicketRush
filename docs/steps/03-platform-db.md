# Step 03 — Platform: database

- **Branch:** `step/03-platform-db`
- **Phase:** 1 (Platform and auth)

## Goal

Everything a module needs to use Postgres safely: a pool that fails fast under load, transactions with the project's rules, migrations, type-safe generated queries, and real-database integration tests that are fast and isolated.

## What was built

| Path | Contents |
|---|---|
| `backend/internal/platform/config/` | `DB` settings: `DATABASE_URL` (required), pool size, acquire / lock / statement / idle-in-transaction timeouts |
| `backend/db/migrations/` | `000001_create_users`, `000002_create_refresh_tokens` (up and down), with named constraints; `migrations.go` embeds the files and runs them (`Up`, `Down`, `DownAll`, `Force`, `Version`) |
| `backend/cmd/migrate/` | `migrate up | down [N] | version | force V` |
| `backend/internal/platform/db/` | `Open` (pool, session timeouts, UTC, ping), `WithTx` (READ COMMITTED, rollback on error or panic, busy → `SERVICE_BUSY`), constraint helpers |
| `backend/internal/platform/dbtest/` | One testcontainers Postgres per test binary, one migrated template, one cloned database per test |
| `backend/sqlc.yaml`, `backend/db/queries/auth.sql`, `backend/internal/auth/authdb/` | sqlc set up with one package per module; first three user queries, generated |
| `backend/cmd/api/` | Opens the database at startup (refuses to start without it), `postgres` readiness check, closes the pool after shutdown |
| `Taskfile.yml` | `migrate:up/down/version/force/new`, `gen`, `gen:check`, `test:go:short`; `check` now verifies generated code; `.env` loading fixed |
| `.github/workflows/ci.yml` | Installs sqlc 1.31.1 and fails if generated code is stale |
| `.env.example` | `DATABASE_URL` and `DB_*` settings |
| Docs | ADR-0010, `learn/database-timeouts.md`, `learn/integration-tests.md`, platform module guide, conventions, runbook, architecture, spec 6.9 |

## Decisions

| Decision | Why | Where |
|---|---|---|
| One sqlc package per module (`authdb`, later `inventorydb`, ...) with `omit_unused_structs` | Keeps table ownership visible in imports | ADR-0010 |
| Session timeouts sent as connection startup parameters | Apply to every query automatically | db.go, learn/database-timeouts.md |
| Acquire timeout, lock timeout, statement timeout, deadlock, too-many-connections → `SERVICE_BUSY` | A clear, retryable 503 instead of hung requests and an exhausted pool | db.go |
| Caller cancellation stays a cancellation | The system was not busy; the client left | db.go |
| `timestamptz` decoded as UTC | pgx defaults to the machine's zone: the same row showed `+05:30` locally and `Z` in CI | db.go, `TestOpen_ReturnsTimesInUTC` |
| One database per test, cloned from a migrated template | Isolation and parallelism at ~60 ms per test | ADR-0010, learn/integration-tests.md |
| Migrations embedded and run by our own `cmd/migrate`; CLI only creates files | One code path for local use, tests and (later) Compose | ADR-0010 |
| API does not migrate on startup | Several instances starting at once must not race on schema changes | spec 6.9 |
| Explicit constraint names; `updated_at = now()` in SQL, no triggers | Code can recognise violations by name; all effects visible in the SQL | conventions 3 |
| Refresh tokens: `token_hash` must be exactly 32 bytes (SHA-256) | The database rejects a plaintext token stored by mistake | migration 000002 |

## Found while building (and now fixed or tested)

1. **`.env` was never loaded by tasks running in `backend/`** (including `task api` from step 02). Task resolves a task's `dotenv` path relative to its `dir`, so it looked for `backend/.env` and silently skipped it. Paths now use `{{.ROOT_DIR}}/.env`. Nobody noticed before because every step 02 setting had a default.
2. **pgx returned timestamps in local time** despite `TimeZone=UTC` on the session. Fixed with a UTC-decoding codec on every connection; test added.
3. **sqlc attached a file header comment to the first query's Go docs.** Comments now go on the line after `-- name:`, which is also how each generated function gets its documentation.

Your local `.env` was missing the step 02 and 03 settings; I appended them from `.env.example` (marked `# Added in step 03`).

## How to verify

```powershell
git switch step/03-platform-db
task up
task migrate:version     # 0 on a fresh database (2 if already migrated)
task migrate:up          # database at version 2 (clean)
task check               # includes the integration tests (Docker must run)
task test:go:short       # unit tests only, no Docker
task api
```

Then `curl.exe http://localhost:8080/readyz` → `{"status":"ready","checks":{"postgres":"ok"}}`. Stop Postgres (`docker compose -f deploy/compose.yaml --env-file .env stop postgres`): `/readyz` → 503, `/healthz` still 200. Start it again: `/readyz` recovers without restarting the API.

## Results when this step was built

| Check | Result |
|---|---|
| `go test ./...` (with integration tests) | all 9 packages pass, ~15 s wall time |
| `go test -short ./...` | all pass in under 4 s, integration tests skipped |
| Integration tests really run | 13/13 in `platform/db` + `db/migrations` reported PASS with `-v` (not SKIP) |
| Coverage | platform/db 91%, db/migrations 82%, cmd/migrate 74%, authdb 93%, config 95% |
| `golangci-lint` | 0 issues |
| `sqlc diff` | clean |
| `actionlint` | clean |
| Manual: migrate on Compose Postgres | 0 → 2; second run no change; tables `users`, `refresh_tokens` present |
| Manual: readiness with Postgres stopped and restarted | 200 → 503 → 200; healthz 200 throughout |

## Review checklist

- [ ] The two migrations match spec 6.1 (columns, constraints, indexes).
- [ ] `WithTx` in `platform/db/db.go`: rollback on every path, busy mapping, cancellation handling.
- [ ] The list of Postgres error codes treated as `SERVICE_BUSY` is right (learn/database-timeouts.md).
- [ ] The default timeouts (1 s acquire, 2 s lock, 5 s statement, 10 s idle in transaction) are acceptable.
- [ ] ADR-0010's choices: per-module sqlc packages, one database per test.
- [ ] `task check` passes on your machine with Docker running.

## Known limits

- Reads outside `WithTx` (single statements on the pool) wait for a connection as long as the request context allows; only transactions enforce `DB_ACQUIRE_TIMEOUT`. Hot paths (holds, checkout) use transactions.
- The worker will want different timeouts (spec 7.3: 5 s lock, 30 s statement); it will read its own `DB_*` values when it is built (step 13).
- No Compose `migrate` service yet; it comes with containerised api/worker (step 36).

## Follow-ups

- Step 04: OpenAPI pipeline (oapi-codegen strict server, TypeScript types, drift check).
