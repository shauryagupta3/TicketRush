# Module: inventory

The only module that changes a seat's status (spec 4.2, 5.1). So far (step 09) it has the **read side**: the seat status snapshot and the sold-out check. Holds, releases, expiry and every status change arrive from step 11.

- **Code:** `backend/internal/inventory/`
- **Owns tables:** `holds`, `user_event_counters` (from step 11); every update of `event_seats` (migration 000005, created by the events module at publish)
- **Reads:** `events.status` (whose seats are public)
- **Queries:** `backend/db/queries/inventory.sql` → `internal/inventory/inventorydb`
- **Decisions:** ADR-0008 (per-seat versions), ADR-0003 (conditional updates, from step 11)
- **Spec:** 5.1 (seat states), 6.3 (`event_seats`), 13.2–13.3 (snapshot and versions)

## Endpoints

| Operation | Security | Success | Errors |
|---|---|---|---|
| `GET /events/{eventId}/seats/status` | public | 200 `SeatStatus`, `Cache-Control: no-store` | `NOT_FOUND` (unknown event or draft) |

`SeatStatus` = `{event_id, as_of, status, versions}`:

- `status`: one character per seat in `seat_idx` order: `A` available, `H` held, `S` sold. `status[i]` is the seat with `seat_idx` i.
- `versions[i]`: that seat's version (`event_seats.version`, +1 on every change). Live changes (WebSocket, step 25) are applied only when their version is higher (ADR-0008).
- `as_of`: the database time of the read.

Published and cancelled events have a snapshot (a cancelled event still shows what was sold); drafts have no seats and answer `NOT_FOUND`. During a high-demand sale this endpoint will require an admission token (spec 11.6, waiting room step).

## Files

| File | Contents |
|---|---|
| `handler.go` | `GetSeatStatus`: service result → `apigen.SeatStatus`, `no-store` |
| `service.go` | `Snapshot`, `SoldOut` |
| `errors.go` | `ErrEventNotFound` |

## How the snapshot is read

One statement (`GetSeatSnapshot`) reads the event's status, `now()` and every seat. Postgres builds the status string with `string_agg(... ORDER BY seat_idx)` and the versions with `array_agg(version ORDER BY seat_idx)`, so the result is **one row**: a string and a `bigint[]`.

| 20,000 seats (developer machine) | One row per seat + `strings.Builder` (first version) | Aggregated in Postgres |
|---|---|---|
| Service call | 42–155 ms | 16–24 ms |
| Go allocations per call | about 40,000 (two per row inside pgx/sqlc) | 37 |
| HTTP round trip (`GET .../seats/status`) | | about 12 ms |
| Response body | | 60 KB fresh / 63 KB mid-sale; gzip: 0.2 KB / 20 KB |

Because everything comes from one statement, the snapshot is consistent and `as_of` is exactly the moment of the read. Seat indexes run `0..n-1` without gaps (venue import), so position in the string equals `seat_idx`.

## Sold out

```go
func (s *Service) SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error)
```

An event is sold out when it **has seats and none is `AVAILABLE` or `HELD`** (a held seat may still come back). Every requested id is in the result; unknown events and drafts are `false`. Each event costs two probes of `event_seats_event_id_status_idx` that stop at the first matching row, so the cost does not depend on the number of seats.

It implements the events module's `SeatAvailability` interface (the `SOLD_OUT` sale state, spec 5.5); when steps 08 and 09 are integrated, `cmd/api` passes `*inventory.Service` to the events service.

## Rules and how they are enforced

| Rule | Where | Test |
|---|---|---|
| Drafts and unknown events have no public seats | `Snapshot` | `TestSnapshot_DraftsAndUnknownEventsAreNotFound` |
| One character and one version per seat, in `seat_idx` order | `GetSeatSnapshot` | `TestSnapshot_OneCharacterAndOneVersionPerSeatInSeatOrder`, `TestSeats_PublishSeatMapAndStatus` |
| `as_of` is the database clock (spec 7.4) | `GetSeatSnapshot` | same |
| Snapshots are never cached | `handler.go` | `TestHandler_GetSeatStatus` |
| Held seats do not make an event sold out | `ListSoldOut` | `TestSoldOut` |
| A HELD seat names its hold and expiry | `event_seats_hold_check` (migration 000005) | used by the test fixtures |

## Known limits

- No holds yet: every seat is `AVAILABLE` until step 11 (tests set `HELD`/`SOLD` with SQL).
- The snapshot is read from Postgres on every request; the 2 s Redis snapshot cache (spec 13.3) comes with realtime (step 25).
- Not gated by admission yet (waiting room step).
