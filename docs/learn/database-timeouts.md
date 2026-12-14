# Database timeouts and SERVICE_BUSY

## The problem

During a flash sale, thousands of requests want the same few seat rows. Postgres makes them queue for the row locks. Without limits, three things go wrong at once:

1. **Requests wait forever.** A request blocked on a lock waits until the lock is released, however long that takes.
2. **The pool runs dry.** Each waiting request holds a database connection while it waits. With 20 connections, 20 stuck requests stop *every* other request, including ones that need no lock at all.
3. **Clients retry into the pile.** The user sees a spinner, refreshes, and adds another waiting request.

The fix is to fail fast and say so: "busy, try again in a moment" is better than a hang.

## The four limits

| Limit | Setting | Default | What it stops |
|---|---|---|---|
| Waiting for a free connection | `DB_ACQUIRE_TIMEOUT` (checked in Go by `WithTx`) | 1 s | Requests queueing for an exhausted pool |
| Waiting for a row lock | `lock_timeout` (Postgres) | 2 s | Requests piling up behind one hot row |
| One statement running | `statement_timeout` (Postgres) | 5 s | A slow query holding a connection |
| A transaction left open doing nothing | `idle_in_transaction_session_timeout` (Postgres) | 10 s | A bug that begins a transaction and never ends it, holding locks |

The three Postgres settings are sent when each connection opens (`platform/db.Open`), so they apply to every query without anyone remembering to set them. You can see them with:

```sql
SHOW lock_timeout;  -- 2s
```

## What the client sees

`platform/db.WithTx` turns all of these into one error: `SERVICE_BUSY`, HTTP 503. It recognises them by Postgres error code:

| Code | Meaning |
|---|---|
| `55P03` lock_not_available | `lock_timeout` expired |
| `57014` query_canceled | `statement_timeout` expired (or the query was cancelled) |
| `40P01` deadlock_detected | Two transactions waited on each other; Postgres killed one |
| `53300` too_many_connections | The server itself is out of connections |

plus Go's `context.DeadlineExceeded` from waiting for a pool connection. The original error is kept as the cause, so the log line says exactly which limit was hit; the client only sees `SERVICE_BUSY`.

One exception: if the **client** cancelled the request (closed the tab), the error stays a cancellation, not `SERVICE_BUSY`, because the system was not busy; nobody is listening anyway.

## Why deadlocks count as "busy"

Our transactions lock rows in one global order (spec 7.2), so deadlocks between them should not happen. If one does, Postgres resolves it by aborting one transaction after `deadlock_timeout` (1 s by default). For the client, retrying is the right move; for us, the logged cause is a bug report.

## How it is tested

`backend/internal/platform/db/db_test.go` reproduces each case against real Postgres:

- one transaction holds `SELECT ... FOR UPDATE` on a row; another tries to update it with `lock_timeout = 100ms` → `SERVICE_BUSY` in well under 2 s;
- `SELECT pg_sleep(5)` with `statement_timeout = 100ms` → `SERVICE_BUSY`;
- a pool of 1 connection, held by the test, with `acquire timeout = 100ms` → `SERVICE_BUSY`;
- the same, but with the caller's context cancelled → a cancellation error, not `SERVICE_BUSY`.

## What comes later

The load tests (step 35) measure how often `SERVICE_BUSY` happens under a flash sale and whether 2 s is the right lock timeout. The hot-seats scenario compares waiting for the lock against skipping locked rows (`SKIP LOCKED`) and failing immediately.
