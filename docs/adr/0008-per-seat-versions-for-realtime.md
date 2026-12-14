# 0008. Per-seat versions instead of stream sequence numbers

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

Seat changes are published to Redis after commit by several processes (any api instance, any worker) and fanned out to browsers through several api instances. Version 1 gave each stream a sequence number and told clients to resync on a gap. But no single place assigns the sequence across publishers, and a publish lost after commit (crash, Redis blip) creates no gap at all, so the client never notices it is wrong.

## Options

1. **Global sequence per event.** A counter in Postgres would make one row hot in every seat transaction; a counter in Redis assigned at publish time can still be reordered between publishers and does not cover lost publishes.
2. **Per-seat version.** `event_seats.version` already increases on every change. Each diff carries `(seat_idx, status, version)`; the client applies a diff only if its version is newer than what it has. Lost publishes are covered by periodic and event-driven resync.

## Decision

Option 2, together with: subscribe before reading the snapshot; a 5-second in-memory replay buffer per hub (and no cached snapshot for a hub that subscribed less than 5 s ago); resync every 60 s with jitter, on reconnect and when the tab becomes visible; disconnect clients whose send buffer fills.

## Consequences

- Duplicate, late and reordered messages are harmless, with no coordination between publishers.
- A lost publish is visible for at most one resync interval (60 s). Holds are still correct because the database decides; the stale seat simply fails with `SEAT_UNAVAILABLE`, which the UI handles.
- Snapshots carry a versions array (about 100 KB for 20,000 seats before compression).

## References

Spec section 13.
