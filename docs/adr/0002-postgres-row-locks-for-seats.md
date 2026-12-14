# 0002. Postgres row locks for seats, not Redis locks

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

The central guarantee is that a seat is never sold twice. Many buyers hit the same seats at the same moment. Redis is in the stack anyway and is fast, so a lock per seat in Redis (`SET NX PX`, or Redlock) is a common suggestion.

## Options

1. **Redis lock per seat, then write to Postgres.** Fast to acquire. But the lock and the data live in different systems: a lock can expire while the holder is paused (GC, network), letting a second buyer in; Redis failover can lose locks; and every path must remember to take the lock. Correctness depends on timing assumptions.
2. **Seat state in Redis as the authority.** Fastest. Then Redis persistence and failover decide whether seats are sold twice, and orders and payments in Postgres can disagree with it.
3. **Postgres row locks and conditional updates.** The seat row is locked and updated in the same transaction that creates the hold, guarded by `WHERE status = 'AVAILABLE'` and a unique index on tickets. Slower per operation, but there is one source of truth.

## Decision

Option 3. Postgres is the only authority for seats, holds, orders and payments. Redis is used for speed and coordination only (waiting room, rate limits, pub/sub, short caches). Losing all Redis data may lose queue positions and rate-limit counters, never a seat, order or payment.

## Consequences

- Correctness does not depend on clocks, lock TTLs or Redis durability.
- Throughput on one hot seat is limited by Postgres row-lock handoff. The load tests measure it; the hot-seats test also compares a `SKIP LOCKED` fail-fast variant.
- `lock_timeout` keeps a pile-up from growing: waiting requests fail fast with `SERVICE_BUSY`.

## References

Spec sections 7 and 8.1; Redis rules in section 11.8.
