# Module: events

Events from draft to sale: creating and editing drafts, price tiers and which venue section is sold at which tier, the public search, the organizer screens, and the derived sale state every page shows. Publishing (step 09) and cancelling (step 30) build on it.

- **Code:** `backend/internal/events/`
- **Owns tables:** `events`, `price_tiers`, `event_section_tiers` (migration 000004); inserts `event_seats` at publish (step 09)
- **Reads, never writes:** `venues`, `venue_sections`, `venue_seats` (see "Read-only use of venue tables" below)
- **Queries:** `backend/db/queries/events.sql` → `internal/events/eventsdb`; publishing and the seat map: `events_publish.sql` → `internal/events/publishdb`
- **Decisions:** ADR-0015 (keyset pagination with an opaque cursor), ADR-0016 (publish keeps every foreign key and raises its own statement timeout)
- **Spec:** 5.5 (status and sale state), 6.3 (tables), 7.4 (clocks), 8.10 (publish), 16.2 / 16.3 (endpoints, errors)

## Endpoints

| Operation | Security | Who | Success | Errors |
|---|---|---|---|---|
| `GET /events` (`listEvents`) | public | anyone | 200 `EventPage` | `VALIDATION_FAILED` (`query.cursor`, `query.limit`, ...) |
| `GET /events/{id}` (`getEvent`) | public | anyone; drafts are 404 | 200 `EventDetail` | `NOT_FOUND` |
| `POST /org/events` (`createEvent`) | bearer | organizer, admin | 201 `EventDetail` (draft) | `VALIDATION_FAILED` (`venue_id`, `starts_at`, `sale_opens_at`, `title`), `FORBIDDEN` |
| `GET /org/events` (`listOrgEvents`) | bearer | organizer (own), admin (all) | 200 `EventPage` | `FORBIDDEN`, `VALIDATION_FAILED` |
| `GET /org/events/{id}` (`getOrgEvent`) | bearer | owner, admin | 200 `EventDetail` | `NOT_FOUND`, `FORBIDDEN` |
| `PATCH /org/events/{id}` (`updateEvent`) | bearer | owner, admin | 200 `EventDetail` | `VALIDATION_FAILED`, `EVENT_NOT_EDITABLE`, `NOT_FOUND`, `FORBIDDEN` |
| `PUT /org/events/{id}/tiers` (`setEventTiers`) | bearer | owner, admin | 200 `EventDetail` | `VALIDATION_FAILED` (`tiers.1.name`, `sections.0.section_id`, `sections.0.tier`), `EVENT_NOT_EDITABLE`, `NOT_FOUND`, `FORBIDDEN` |
| `POST /org/events/{id}/publish` (`publishEvent`) | bearer | owner, admin | 200 `EventDetail` (published) | `EVENT_NOT_EDITABLE` (not a draft), `EVENT_NOT_PUBLISHABLE` (`details.sections`: unmapped sections; no tiers; already started), `NOT_FOUND`, `FORBIDDEN` |
| `GET /events/{id}/seatmap` (`getEventSeatMap`) | public | anyone; published or cancelled only | 200 `EventSeatMap`, or 304 for a matching `If-None-Match` | `NOT_FOUND` |

`EventDetail` carries the tiers (in sort order), `section_tiers` (in the venue's section order, with section names), `price_from_paise` (cheapest tier, `null` without tiers), `seat_total` (set at publish), the timestamps and `server_time`.

## Files

| File | Contents |
|---|---|
| `handler.go` | Strict handlers: API types ↔ service; `Handler.EventDetail` for publishing |
| `service.go` | Business rules: create, update, set tiers, reads, lists; `SeatAvailability` |
| `salestate.go` | `Status`, `SaleState`, the pure `SaleStateAt` function |
| `cursor.go` | Opaque keyset cursors, page sizes |
| `errors.go` | The module's API errors, publishing's included |
| `publish_service.go` | Publishing (one transaction) and the seat map |
| `publish_handler.go` | Strict handlers for publish and the seat map; `EventDetailReader` |
| `eventsdb/`, `publishdb/` | sqlc-generated queries (do not edit) |

There is no `repo.go`: like `auth`, the service calls its generated packages directly; a wrapper would add nothing. Publishing has its own files, types (`PublishService`, `PublishHandler`) and query package because steps 08 and 09 were built in parallel; they may be merged into `Service` and `Handler` later.

## Rules and how they are enforced

| Rule | Where | Test |
|---|---|---|
| Only organizers and admins create; the caller owns the draft | `Service.Create` + `identity.Require` | `TestCreate_OnlyOrganizersAndAdmins`, `TestCreate_KeepsGivenOptionalFields` |
| The venue must exist | FK `events_venue_id_fkey` → `fields.venue_id` | `TestCreate_Validation/unknown_venue` |
| Starts in the future; sale opens before the start | `scheduleErrors` on the database clock + CHECK `events_sale_before_start_check` | `TestScheduleErrors`, `TestCreate_Validation`, `TestUpdate_DraftScheduleMustStayValid` |
| Defaults: not high-demand, admission rate 20/s, cap 1000 | `Service.Create` (and column defaults) | `TestCreate_StoresDraftWithDefaults` |
| Owner or admin; others `FORBIDDEN`, unknown `NOT_FOUND` | `lockOwnEvent`, `checkOwner` | `TestUpdate_Access`, `TestGetOwn_Access`, `TestSetTiers_OnlyOwnDrafts`, `TestEventsAPI_Access` |
| Draft: any field; published: only admission rate and cap; cancelled: nothing (`EVENT_NOT_EDITABLE`) | `Service.Update`; SQL `WHERE status = 'DRAFT'` / `'PUBLISHED'` | `TestUpdate_PublishedOnlyAdmission`, `TestUpdate_CancelledNothing` |
| Concurrent edits of one event cannot interleave | `LockEvent` (`SELECT ... FOR UPDATE`) in every change | `TestConcurrentUpdate_NoLostUpdates`, `TestConcurrentUpdate_ScheduleStaysValid` (both fail without the lock: checked) |
| Tiers: drafts only; names unique ignoring case; each section once, in the event's venue, naming a tier of the request; sort order = request order | `planTiers`, `checkSectionsInVenue` | `TestPlanTiers`, `TestSetTiers_Validation` |
| Tiers and mapping replaced atomically | one transaction in `SetTiers`; detail reads tiers + mapping in one statement | `TestSetTiers_FailureKeepsTheOldTiers`, `TestConcurrentSetTiers_ReadersSeeOldOrNewNeverAMix` |
| Drafts are not public | `Service.Get` | `TestGet_PublicSeesPublishedAndCancelledOnly`, API test |
| Public list: published or cancelled, not started, filters city (exact, any case) / category / from (incl.) / to (excl.) / q (substring, any case, `%` `_` literal) | `ListPublicEvents` | `TestSearch_Filters`, `TestEscapeLike` |
| Lists page with a keyset cursor; bad cursor → `query.cursor` | `cursor.go` (ADR-0015) | `TestCursor_*`, `TestSearch_PagesThroughEveryEventOnce`, `TestSearch_RejectsBadCursors`, `TestListOwn_*` |
| Sale state derived from the database clock (spec 5.5, 7.4); `server_time` is that clock | `SaleStateAt`; `now()` returned by the same query | `TestSaleStateAt` (21 cases incl. every boundary), `TestSaleState_FromTheDatabaseClockAndSeatAvailability` |

### The sale state

`SaleStateAt(window, now, soldOut)` checks, in order: `DRAFT`; `CANCELLED` (even after the start); `SALE_CLOSED` when `now ≥ starts_at`; `SOLD_OUT` / `ON_SALE` when `now ≥ sale_opens_at`; `LOBBY` for high-demand events when `now ≥ sale_opens_at − 15 min`; otherwise `UPCOMING`. Every window includes its start and excludes its end.

`now` is never the app server's clock: the query that reads the event also returns Postgres `now()`, so a list or a detail is judged at one instant, and `server_time` in the response is that same instant.

### Sold out

Seats belong to the inventory module, so the events module asks through a small interface declared in its own package:

```go
type SeatAvailability interface {
    SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}
```

It is passed to `NewService`; `nil` means "never sold out" (tests use that). `cmd/api` passes the inventory service, and `cmd/api/server.go` makes the compiler check that it fits. Only events whose sale window is open are looked up, in one call per page.

### Publishing and the seat map

`POST /org/events/{id}/publish` runs one transaction: lock the event row (lock order 3, the same `FOR UPDATE` as edits and tier changes, so they serialize); require `DRAFT` (`EVENT_NOT_EDITABLE`), a future start by the database clock, a tier for every section of the venue (`EVENT_NOT_PUBLISHABLE` with `details.sections`) and at least one tier; insert every seat with one `INSERT ... SELECT` from `venue_seats` joined with `event_section_tiers` (AVAILABLE, version 0, the section's tier); check the count against `venues.seat_count`; set `PUBLISHED`, `seat_total`, `published_at`. Creating 20,000 seats runs 60,000 foreign-key checks and takes 1.5–3.5 s on Docker Desktop, so this transaction alone raises `statement_timeout` to 30 s (ADR-0016). The response is the `EventDetail`, rendered by the events `Handler` through the `EventDetailReader` interface.

`GET /events/{id}/seatmap` (published or cancelled): tiers in sort order and `seat_tier[i]` = index of seat i's tier. It never changes after publishing: `Cache-Control: public, max-age=86400`, a strong ETag from (format version, event id, `published_at`), and `If-None-Match` answers 304 without reading the seats.

| Rule | Where | Test |
|---|---|---|
| Owner or admin publishes, drafts only, future start, every section mapped, at least one tier | `PublishService.Publish` | `publish_service_test.go` (table of rule cases) |
| All seats or none; publish happens once under concurrency | one transaction, row lock, seat-count guard | rollback test, 8 parallel publishes |
| 20,000 seats fit the timeout | `SetPublishStatementTimeout` (transaction-local) | 20k timing test; override test fails without it |
| Seat map only for published or cancelled events; 304 on a matching ETag | `PublishService.SeatMap` | `publish_handler_test.go`, `cmd/api/seats_test.go` |

## Read-only use of venue tables

Spec 4.2 says a module reads another module's data through that module's Go interface. The venues module (step 07) was built at the same time as this one, so its code could not be called. Decision (given by the lead for step 08): the events module's own SQL may **read** `venues` and `venue_sections`, and must never write them.

| Read | Why |
|---|---|
| `venues.name`, `venues.city` joined into lists and details | Listings show where an event is; filtering by city needs the join in SQL anyway |
| `venue_sections` ids for the event's venue | `setEventTiers` checks every section belongs to the event's venue |
| `venue_sections.name`, `sort_order` | `section_tiers` in the detail shows section names in the venue's order |
| `events_venue_id_fkey` | `createEvent` relies on the foreign key to reject unknown venues |
| `venue_seats` of the event's venue, `venues.seat_count` | Publishing copies every seat into `event_seats` in one statement and checks the count |

This is safe because venue layouts are immutable after import (spec 6.2) and an event's venue never changes, so nothing read can go stale under the module's feet. If a venues service interface appears later, these reads can move behind it without changing the API.

## How other modules use it

| Need | Use |
|---|---|
| Publishing answers with the event detail | `(*events.Handler).EventDetail(ctx, id) (apigen.EventDetail, error)`: the organizer view, drafts included, no access check (the caller checks) |
| The seed creates and publishes demo events | `Service.Create`, `Service.SetTiers`, `PublishService.Publish` as the organizer (`cmd/seed/events.go`) |
| Business rules on an event | `(*events.Service).Detail(ctx, id)` |
| Sold-out state | Implement `events.SeatAvailability` (inventory) and pass it to `events.NewService` |

## Known limits

- **No idempotency yet:** spec 16.2 marks `POST /org/events` "Idem"; `Idempotency-Key` handling arrives with the idempotency module. A retried create can make a second draft.
- **Section membership is checked by the service, not a constraint.** `event_section_tiers` has no `venue_id` column, so the database cannot tie a section to the event's venue; the check runs under the event's row lock, and venues and event venues never change, so it cannot be bypassed through the API.
- **Tier constraint errors name the list, not the tier** (`fields.tiers`): tiers are inserted in one statement. The schema and `planTiers` catch every such case first; the mapping is a fallback.
- **Search uses `ILIKE '%q%'`**, which cannot use an index: fine for thousands of events, not millions. A trigram index (`pg_trgm`) is the next step if needed.
- **Generic plans:** the optional filters are `(param IS NULL OR ...)` in one query (ADR-0015 consequences).
- Another organizer gets `FORBIDDEN` (not `NOT_FOUND`) for an event that exists, so event IDs are not secret to organizers. Public events are public anyway; draft IDs are UUIDv7 and not guessable.
