# 0010. Database access: per-module sqlc packages, pool rules, one database per test

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 03

## Context

Every module from step 05 on talks to Postgres. Three things had to be settled before the first module: how SQL becomes Go code without hiding the locking statements, how the pool protects the system under load, and how tests get a real database without being slow or interfering with each other.

## Options and decisions

### Generated query code

1. **One sqlc package for all queries.** Simple, but any module could call any other module's SQL, breaking the ownership rule (spec 4.2).
2. **One sqlc package per module** (`internal/<module>/<module>db`), each generated from `db/queries/<module>.sql`, sharing the migrations as schema.

**Chosen: 2**, with `omit_unused_structs` so each package only contains the row types its queries return. The import path makes cross-module SQL visible in review.

### Pool behaviour under load

Every connection gets `lock_timeout`, `statement_timeout` and `idle_in_transaction_session_timeout` as startup parameters, and `WithTx` waits at most `DB_ACQUIRE_TIMEOUT` for a connection. All of these, plus deadlocks and "too many connections", come back as `SERVICE_BUSY` (503). Business errors and other database errors pass through untouched.

Alternative considered: leave timeouts to the request context only. Rejected because a request waiting on a row lock would hold its connection until the client gave up, and under a flash sale waiting requests would exhaust the pool.

`timestamptz` values are decoded in UTC on every connection; by default pgx uses the machine's local zone, which made the same data render differently on a developer laptop and in CI.

### Test databases

1. **Shared local database** (the Compose one). Fast to start, but tests see each other's data, cannot run in parallel and depend on the developer's state.
2. **SQLite or mocks.** No row locks, no `SKIP LOCKED`, different constraint behaviour: useless for a project whose point is Postgres concurrency.
3. **testcontainers-go: one Postgres container per test binary, one database per test** cloned from a migrated template (`CREATE DATABASE ... TEMPLATE`).

**Chosen: 3.** Starting the container costs about 5 s per test package; each further test costs about 60 ms. Tests are isolated and can run in parallel. `go test -short` skips them for a quick loop without Docker.

### Running migrations

Migrations are embedded in the binary (`backend/db/migrations`) and applied by `cmd/migrate` (and by the test helper) through golang-migrate's pgx v5 driver. The golang-migrate CLI is only used to create new empty files. The api never migrates on startup: with several instances starting at once, migrations must be one deliberate step.

## Consequences

- Each module's SQL is reviewable in one file, and its generated package can only be used by that module by convention plus visible imports.
- A stuck lock costs a client a fast 503 instead of a hung request and a held connection.
- Integration tests need Docker locally and in CI (GitHub's Ubuntu runners have it).
- Generated code is committed; CI runs `sqlc diff` so it cannot go stale.

## References

`backend/sqlc.yaml`, `backend/internal/platform/db/db.go`, `backend/internal/platform/dbtest/dbtest.go`, `backend/db/migrations/`, spec 6.9 and 7.3, [learn/database-timeouts.md](../learn/database-timeouts.md), [learn/integration-tests.md](../learn/integration-tests.md).
