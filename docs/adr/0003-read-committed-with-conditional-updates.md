# 0003. READ COMMITTED with conditional updates, not SERIALIZABLE

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

Concurrent transactions read and change the same seats, holds and orders. Postgres offers READ COMMITTED (default), REPEATABLE READ and SERIALIZABLE.

## Options

1. **SERIALIZABLE everywhere.** Postgres detects any anomaly and aborts one transaction with a serialization failure. Simple to reason about, but under a flash sale many transactions abort and must be retried, with false positives from predicate locks; retries add latency and load exactly when the system is busiest. It also hides *why* the code is correct.
2. **REPEATABLE READ.** Concurrent updates of the same row fail with serialization errors instead of waiting and re-checking; same retry problem.
3. **READ COMMITTED with conditional updates.** Every state change is one `UPDATE ... WHERE status = <expected>`. When the row was changed by a transaction that committed while we waited for its lock, Postgres re-evaluates the `WHERE` on the newest version, so the loser updates zero rows and takes its fallback path. Uniqueness is enforced by unique indexes. Multi-row operations lock in a fixed global order.

## Decision

Option 3 for every transaction. The affected-row count decides success. The global lock order in spec section 7.2 is mandatory, and every locking query states its rows and position in a comment.

## Consequences

- No serialization-retry loops; losers fail cleanly with a business error (`SEAT_UNAVAILABLE`).
- Correctness depends on every statement being written this way, so each core transaction gets an integration test that runs it concurrently, and the invariant checker runs after every concurrency test.
- Reads that decide something must either lock (`FOR UPDATE`) or be re-checked by a later conditional update. Code review checks for check-then-act.

## References

Spec sections 7.1–7.2, 8; PostgreSQL documentation, "Transaction Isolation", READ COMMITTED.
