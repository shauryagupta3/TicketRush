# Integration tests with a real Postgres

## Why not mocks

TicketRush's correctness lives in the database: row locks, `WHERE status = 'AVAILABLE'` re-checks, unique indexes, `SKIP LOCKED`. A mock or SQLite cannot reproduce any of that. Tests that matter must run against the same Postgres version as production.

## How it works

`backend/internal/platform/dbtest` does three things:

1. **One container per test binary.** The first test that asks for a database starts `postgres:19-alpine` with testcontainers-go (durability switched off: `fsync=off`, because test data is thrown away). `go test ./...` builds one binary per package, so each package with integration tests starts its own container (about 5 s). testcontainers' "reaper" container removes them when the tests finish, even if the run crashes.
2. **One migrated template.** Right after starting, it creates a database `ticketrush_template` and runs every migration on it, once.
3. **One database per test.** Each call to `dbtest.URL(t)` (or `dbtest.Open(t)`) runs `CREATE DATABASE test_<random> TEMPLATE ticketrush_template`. Postgres copies the template's files, which takes about 60 ms, so every test starts from a clean, fully migrated schema and cannot see other tests' data. The database is dropped when the test ends.

```go
func TestSomething(t *testing.T) {
    d := dbtest.Open(t)          // fresh migrated database + pool, closed at the end
    // ... use d.Pool or d.WithTx
}
```

Need different pool settings? Change the config first:

```go
cfg := dbtest.Config(t)
cfg.LockTimeout = 100 * time.Millisecond
d := dbtest.OpenWith(t, cfg)
```

Testing the migrations themselves? `dbtest.EmptyURL(t)` gives a database with nothing applied.

## Running them

| Command | Runs |
|---|---|
| `task test:go` | everything (Docker must be running) |
| `task test:go:short` | unit tests only, in a few seconds, no Docker |
| `go test -run TestWithTx ./internal/platform/db/` | one package, matching tests |

Integration tests call `t.Skip` under `-short`, so the same files serve both loops.

## In CI

GitHub's Ubuntu runners have Docker, so CI runs the full suite, with the race detector on.

## Cost and limits

- About 5 s of container start-up per package that uses a database; packages run in parallel, so the whole suite takes roughly as long as the slowest package (about 15 s today).
- The first run on a machine downloads the image.
- The container log lines (🐳, ✅) appear only when a package fails; they help diagnose Docker problems.
