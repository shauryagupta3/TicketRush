# Module: events

Events from draft to sale: creating and editing drafts, price tiers and which venue section is sold at which tier, the public search, the organizer screens, and the derived sale state every page shows. Publishing (step 09) and cancelling (step 30) build on it.

- **Code:** `backend/internal/events/`
- **Owns tables:** `events`, `price_tiers`, `event_section_tiers` (migration 000004); inserts `event_seats` at publish (step 09)
- **Reads, never writes:** `venues`, `venue_sections` (see "Read-only use of venue tables" below)
- **Queries:** `backend/db/queries/events.sql` → `internal/events/eventsdb`
- **Decisions:** ADR-0015 (keyset pagination with an opaque cursor)
- **Spec:** 5.5 (status and sale state), 6.3 (tables), 7.4 (clocks), 16.2 / 16.3 (endpoints, errors)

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

`EventDetail` carries the tiers (in sort order), `section_tiers` (in the venue's section order, with section names), `price_from_paise` (cheapest tier, `null` without tiers), `seat_total` (set at publish), the timestamps and `server_time`.

## Files

| File | Contents |
|---|---|
| `handler.go` | Strict handlers: API types ↔ service; `Handler.EventDetail` for publishing |
| `service.go` | Business rules: create, update, set tiers, reads, lists; `SeatAvailability` |
| `salestate.go` | `Status`, `SaleState`, the pure `SaleStateAt` function |
| `cursor.go` | Opaque keyset cursors, page sizes |
| `errors.go` | The module's API errors |
| `eventsdb/` | sqlc-generated queries (do not edit) |

There is no `repo.go`: like `auth`, the service calls its generated `eventsdb` package directly; a wrapper would add nothing. Step 09 adds `publish_*.go` files and a `publishdb` package to this folder.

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

It is passed to `NewService`; `nil` means "never sold out" (the state until step 09). Only events whose sale window is open are looked up, in one call per page.

## Read-only use of venue tables

Spec 4.2 says a module reads another module's data through that module's Go interface. The venues module (step 07) was built at the same time as this one, so its code could not be called. Decision (given by the lead for step 08): the events module's own SQL may **read** `venues` and `venue_sections`, and must never write them.

| Read | Why |
|---|---|
| `venues.name`, `venues.city` joined into lists and details | Listings show where an event is; filtering by city needs the join in SQL anyway |
| `venue_sections` ids for the event's venue | `setEventTiers` checks every section belongs to the event's venue |
| `venue_sections.name`, `sort_order` | `section_tiers` in the detail shows section names in the venue's order |
| `events_venue_id_fkey` | `createEvent` relies on the foreign key to reject unknown venues |

This is safe because venue layouts are immutable after import (spec 6.2) and an event's venue never changes, so nothing read can go stale under the module's feet. If a venues service interface appears later, these reads can move behind it without changing the API.

## How other modules use it

| Need | Use |
|---|---|
| Publishing (step 09) answers with the event detail | `(*events.Handler).EventDetail(ctx, id) (apigen.EventDetail, error)`: the organizer view, drafts included, no access check (the caller checks) |
| Business rules on an event | `(*events.Service).Detail(ctx, id)` |
| Sold-out state | Implement `events.SeatAvailability` (inventory) and pass it to `events.NewService` |

## Known limits

- **No idempotency yet:** spec 16.2 marks `POST /org/events` "Idem"; `Idempotency-Key` handling arrives with the idempotency module. A retried create can make a second draft.
- **Section membership is checked by the service, not a constraint.** `event_section_tiers` has no `venue_id` column, so the database cannot tie a section to the event's venue; the check runs under the event's row lock, and venues and event venues never change, so it cannot be bypassed through the API.
- **Tier constraint errors name the list, not the tier** (`fields.tiers`): tiers are inserted in one statement. The schema and `planTiers` catch every such case first; the mapping is a fallback.
- **Search uses `ILIKE '%q%'`**, which cannot use an index: fine for thousands of events, not millions. A trigram index (`pg_trgm`) is the next step if needed.
- **Generic plans:** the optional filters are `(param IS NULL OR ...)` in one query (ADR-0015 consequences).
- Another organizer gets `FORBIDDEN` (not `NOT_FOUND`) for an event that exists, so event IDs are not secret to organizers. Public events are public anyway; draft IDs are UUIDv7 and not guessable.
