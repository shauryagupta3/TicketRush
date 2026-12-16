# 0016. Publishing keeps every foreign key and runs with its own statement timeout

- **Status:** Accepted
- **Date:** 2026-12-16
- **Step:** 09

## Context

Publishing an event creates one `event_seats` row per venue seat with a single `INSERT ... SELECT` (spec 8.10). The spec expected 20,000 seats to take "a fraction of a second". Measured in step 09 (Postgres 19 in Docker Desktop on Windows, `fsync=off`, steady state, 20,000 seats):

| `event_seats` as migrated, minus | INSERT time |
|---|---|
| nothing (3 foreign keys, 6 indexes) | 2.74–3.70 s |
| the `event_id` foreign key | 2.14–2.50 s |
| all three foreign keys | 0.44–0.52 s |
| the foreign keys and two secondary indexes | 0.26–0.32 s |

Each foreign key costs one row-level check per inserted row (60,000 checks), about 0.7–0.8 s per key here. The venue-seat check also takes a `KEY SHARE` lock on every venue seat, which writes to each of those rows. The api pool's `statement_timeout` is 5 s (spec 7.3), so a 20,000-seat publish was within a busy moment of failing with `SERVICE_BUSY`, and a larger venue would always fail.

## Options

1. **Drop the foreign keys** that look redundant: `event_id` is implied by the composite tier key (a tier belongs to an existing event), and the venue seat comes from `venue_seats` by construction. About 6× faster. But "constraints first" (conventions §3) is a project rule, `event_seats` is the table every invariant check starts from, and deleting events would need cascade changes on the tier key.
2. **Keep the foreign keys and accept a slow publish**, with a statement timeout that fits it for that one transaction (`set_config('statement_timeout', '30000ms', true)`, local to the transaction). `lock_timeout` stays at 2 s, so a publish that waits on a lock still fails fast.
3. **Run publishing as a background job** in the worker (30 s timeout) and report progress. Correct, but a queue, a job state and polling in the organizer UI for an action that happens once per event.
4. **Raise the api pool's statement timeout** for everyone. Weakens the protection of every hot request to suit one rare one.

## Decision

Option 2. `PublishService.Publish` calls `SetPublishStatementTimeout` (30 s) inside its transaction, right before the insert. All foreign keys stay. A test proves the publish succeeds under a 50 ms pool limit and that the connection is back to the pool limit afterwards.

## Consequences

- Integrity is unchanged; the cost is paid once per event, by the organizer, not by buyers.
- Publishing a 20,000-seat event takes 1.5–3.6 s on a developer machine. The HTTP write timeout (30 s) and the 30 s statement timeout leave headroom; the organizer UI should show progress for publishing.
- While a publish runs, its event row is locked (only publish and cancel take it) and the venue seats are `KEY SHARE`-locked, which blocks nothing that happens to venues (they are immutable).
- Revisit if venues grow well past 20,000 seats, if Postgres gains batched foreign-key checks, or if Linux measurements (CI, deployment) show the publish is fast enough without the override.

## References

Spec 7.2, 7.3, 8.10; `backend/db/queries/events_publish.sql` (`SetPublishStatementTimeout`, `InsertEventSeats`); `backend/internal/events/publish_service.go`; `TestPublish_TwentyThousandSeats`, `TestPublish_OutlivesThePoolStatementTimeoutOnlyForItself`; docs/steps/09-publish-seatmap.md.
