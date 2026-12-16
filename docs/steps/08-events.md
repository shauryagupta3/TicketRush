# Step 08 — Events

- **Branch:** `step/08-events`
- **Phase:** 2 (Catalogue)
- **Built in parallel with:** step 07 (venues), step 09 (publish and seat map), step 10 (frontend catalogue), on top of the shared contract commits

## Goal

The event catalogue behind the agreed contract (commit `a26c8ed`): organizers create and edit draft events, set price tiers and which venue section is sold at which tier; everyone searches published events and sees each event's derived sale state. Publishing itself is step 09.

## What was built

| Path | Contents |
|---|---|
| `backend/db/queries/events.sql` | Database clock, create, detail (with venue), tiers joined with their sections, row lock, draft and admission updates, venue section check, tier replacement (batched `unnest` inserts), public search and organizer list with keyset paging |
| `backend/sqlc.yaml` | `eventsdb` package (same options as `authdb`) |
| `backend/internal/events/` | `service.go` (rules), `handler.go` (strict handlers, `EventDetail` for step 09), `salestate.go` (pure sale state), `cursor.go` (opaque cursors), `errors.go` (`EVENT_NOT_EDITABLE`, not found, not owner, bad cursor), `doc.go`; `eventsdb/` generated |
| `backend/internal/events/*_test.go` | Unit tests (sale state, cursor, validation) and integration tests (every operation and rule, concurrency) |
| `backend/cmd/api/main.go` | Real events service and handler wired in, `SeatAvailability` nil for now |
| `backend/cmd/api/events_test.go` | API tests over real HTTP, every response checked against the spec |
| Docs | This log, `modules/events.md`, ADR-0015, spec 6.3 (two sentences) |

## Decisions

| Decision | Why | Where |
|---|---|---|
| Keyset pagination with an opaque base64url-JSON cursor (`(starts_at, id)` public, `(created_at, id) DESC` organizer), fetch `limit + 1` | Stable pages while events change, constant cost per page, sort key not part of the API | ADR-0015, `cursor.go` |
| A cursor names its list (`k: p / o`) | A public cursor sent to the organizer list is refused instead of silently mispaging | `cursor.go`, `TestSearch_RejectsBadCursors` |
| Bad cursor → `details.fields["query.cursor"]` | The request validator already names query parameters `query.<name>` (`query.limit`), so a too-long cursor (schema) and an undecodable one (service) give the same key. The step brief said `fields.cursor`; I read that as "the cursor field" and kept the existing naming | `errors.go` |
| `now` comes from Postgres in the same statement that reads the event(s) | Sale state and `server_time` agree exactly; spec 7.4 | `GetEvent`, `ListPublicEvents`, `ListOrgEvents`, `LockEvent` return `db_now` |
| Sale state as a pure function with a priority order (draft, cancelled, closed, open, lobby, upcoming) | Table-tested at every boundary without a database | `SaleStateAt`, `TestSaleStateAt` |
| `SeatAvailability` asked only for events whose sale window is open, once per page | `SOLD_OUT` is only possible then; avoids a seat query per listed event | `applySaleStates` |
| Every change locks the event row (`SELECT ... FOR UPDATE`), merges in Go, writes the full row | No lost updates between concurrent edits; cross-field rules (`sale_opens_at < starts_at`) are judged against the latest row | `LockEvent`, `TestConcurrentUpdate_*` |
| Two update queries: `UpdateDraftEvent ... WHERE status = 'DRAFT'`, `UpdateEventAdmission ... WHERE status = 'PUBLISHED'` | The SQL itself shows which fields each status may change (ADR-0003 style conditional update) | `events.sql` |
| Tier replacement = delete mapping, delete tiers, insert tiers, insert mapping, in one transaction; the detail reads tiers and mapping in one joined statement | Writers are atomic; readers always see one consistent set | `replaceTiers`, `ListEventTiers` |
| Tier names trimmed, unique ignoring case; section references match tier names ignoring case | "Gold" and "gold" as two tiers would confuse buyers; references should not fail on case | `planTiers` |
| Unknown venue detected by the foreign key `events_venue_id_fkey`, not a pre-check | One statement, no race, named-constraint mapping as the conventions ask | `eventWriteError` |
| Constraint violations mapped back to field errors (`events_*_check`, `price_tiers_*_check`) | A gap between Go checks and the schema still answers 400, not 500 | `eventWriteError`, `tierWriteError` |
| `price_from_paise`: `COALESCE(min(price), 0)` in SQL, 0 → `null` in Go | sqlc infers the subquery as non-null; prices are > 0 by constraint, so 0 cannot be a real price | `summaryOf` |
| No `repo.go` | Same as `auth`: the generated package is the repository | `modules/events.md` |
| Read-only SQL access to `venues` / `venue_sections` (given by the lead) | Step 07 built in parallel; venue layouts are immutable | `modules/events.md` "Read-only use of venue tables" |

## Deviations from the contract

None in the migration or the OpenAPI file: `task gen` was not needed for the contract, only for the new sqlc package. Behaviour notes:

- Spec 7.2 says only publish and cancel lock an event row; updates and tier changes now lock it too (position 3 of the order, nothing else is locked in those transactions). See "Integration notes".
- Spec 6.3 got two sentences: case-insensitive tier names, and the section-belongs-to-venue check being a service check.

## Found while building

1. **sqlc does not know multi-argument `unnest(a, b, c)`** (`function unnest(unknown, unknown, ...) does not exist`). Several single-argument `unnest` calls in one `SELECT` list advance together (Postgres 10+), which sqlc accepts.
2. **sqlc infers a scalar subquery or a `LEFT JOIN LATERAL` aggregate as non-null** once cast, and as `interface{}` without the cast. `COALESCE(..., 0)` plus the `price > 0` constraint gives a typed, honest column.
3. **The lock is load-bearing, and the tests prove it.** With `FOR UPDATE` removed, `TestConcurrentUpdate_NoLostUpdates` lost fields in every round and `TestConcurrentUpdate_ScheduleStaysValid` let both conflicting edits commit in 3 of 5 rounds. With the lock both pass 5 runs in a row.
4. **A time-based API test was flaky under load:** `from`/`to` bounds exactly on an event's start time moved across it when the run was slow. Bounds are now half a day from any start time.
5. **`task check` failed in `internal/platform/db`** (not this step's code) in 3 of 3 full runs on this machine with testcontainers' "get provider: rootless Docker is not supported on Windows". Cause, from testcontainers-go v0.45.0 `internal/core/docker_host.go`: without `DOCKER_HOST`, it detects Docker on Windows with `os.Stat("//./pipe/docker_engine")`, which fails while every instance of the named pipe is busy (several test binaries, plus other worktrees' tests, starting containers at once). The last fallback, the rootless socket, then reports this misleading error. The package passes when run alone. Setting `DOCKER_HOST=npipe:////./pipe/docker_engine` skips the stat (the Docker client waits for a busy pipe instead), and `task check` then passes. This step adds one more package that starts a container, which makes the collision more likely.

## How to verify

```powershell
git switch step/08-events
task check
```

Manual (needs a venue; until step 07 is merged insert one with SQL, see `cmd/api/events_test.go` `insertTestVenue`):

```powershell
task up; task migrate:up; task api
# register, make the user an organizer in psql, log in, then:
# POST /api/v1/org/events, PUT /api/v1/org/events/{id}/tiers, GET /api/v1/org/events/{id}
# GET /api/v1/events (empty until published), GET /api/v1/events?city=pune&q=rock
```

## Results when this step was built

| Check | Result |
|---|---|
| `internal/events` | 39 tests (12 unit, 27 integration) with 68 subtests, all pass; `go test -short` runs the 12 unit tests and skips the 27 integration tests |
| Sale state table | 21 cases: every status, both edges of the lobby, sale and start windows (exact instant and ±1 ns), sold out inside and outside the window |
| Concurrency | `TestConcurrentUpdate_NoLostUpdates` (6 parallel edits × 5 rounds), `TestConcurrentUpdate_ScheduleStaysValid` (5 rounds), `TestConcurrentSetTiers_ReadersSeeOldOrNewNeverAMix` (2 writers × 15 swaps, 3 readers): pass 5 runs in a row; the first two fail without the row lock |
| API tests (`cmd/api/events_test.go`) | 5 tests, 25 subtests: create → tiers → publish (SQL) → public get; drafts 404 publicly; published edits limited to admission; customer, anonymous and other-organizer access; field keys (`venue_id`, `starts_at`, `sale_opens_at`, `tiers.1.name`, `sections.1.section_id`, `sections.0.tier`, `query.cursor`, `query.limit`); filters, public paging, organizer paging, admin sees all. Every response validated against `openapi.yaml` |
| `golangci-lint run` | 0 issues (one `//nolint:gosec` on the bounded `int → int32` conversion, with its reason) |
| `task check` | Without `DOCKER_HOST`: failed 3 of 3 times, only in `internal/platform/db` (Docker detection under parallel load, "Found while building" 5). With `$env:DOCKER_HOST = 'npipe:////./pipe/docker_engine'`: **pass**: gen:check, lint (Go and frontend), typecheck, build, every Go package (`internal/events` 37 s, `cmd/api` 34 s), frontend 41 tests in 4 files, frontend build, compose check |

## Review checklist

- [ ] `SaleStateAt` order and boundaries match spec 5.5 (cancelled beats closed; lobby only for high-demand; `[start, end)` windows).
- [ ] Every `now` comes from Postgres (`db_now`), never `time.Now()` in the service.
- [ ] `Service.Update`: draft vs published vs cancelled branches; the schedule check also runs when only the title changes.
- [ ] `LockEvent` comment and its place in the lock order (spec 7.2, see integration notes).
- [ ] `SetTiers`: everything inside one transaction; validation keys match the request's JSON paths.
- [ ] `ListPublicEvents`: `ESCAPE '\'` together with `escapeLike`; `starts_at > now()`; status filter.
- [ ] The read-only venue exception in `modules/events.md` is acceptable.
- [ ] `query.cursor` vs `cursor` as the field key (decision above).

## Known limits

See `docs/modules/events.md` "Known limits": no idempotency key yet, section membership is a service check, tier constraint errors name the list, `ILIKE` search without an index, generic plans for optional filters, organizers can tell that another organizer's event ID exists.

## Integration notes for the lead

Shared documents I was not allowed to edit, and what they need:

| File | Change |
|---|---|
| `docs/spec.md` 7.2 | Line 3 of the lock order: "events (publish, cancel, update and tier changes lock an event row)" |
| `docs/roadmap.md` | Step 08 status |
| `docs/README.md` | Link `modules/events.md`, ADR-0015 |
| `docs/adr/README.md` | Add ADR-0015 |
| `docs/architecture.md` / `docs/conventions.md` 2.1 | Mention the read-only exception: events reads `venues` and `venue_sections` in its own SQL (documented in `modules/events.md`), or replace it with a venues interface after step 07 |
| `docs/runbook.md` (and maybe `Taskfile.yml` `test:go`) | On Windows, set `DOCKER_HOST=npipe:////./pipe/docker_engine` for integration tests, or put `tc.host=npipe:////./pipe/docker_engine` in `~/.testcontainers.properties`. Without it, parallel test binaries can fail Docker detection ("Found while building" 5). CI on Linux is not affected |

Wiring at integration (step 09 merged after this one):

1. **SeatAvailability.** The inventory module implements `events.SeatAvailability` (signature exactly `SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error)`). In `cmd/api/main.go` replace the `nil`:
   ```go
   inventorySvc := inventory.NewService(...)
   eventsSvc := events.NewService(database, inventorySvc, logger)
   ```
   and add `var _ events.SeatAvailability = (*inventory.Service)(nil)` somewhere (inventory or main) so the compiler checks it. With it, the existing tests keep passing; `TestSaleState_FromTheDatabaseClockAndSeatAvailability` shows the expected behaviour with a fake.
2. **EventDetail for publish.** `events.NewHandler(svc)` now takes the service. Step 09's `PublishHandler` can hold the `*events.Handler` (`eventsHandler := events.NewHandler(eventsSvc)`, then `events.NewPublishHandler(..., eventsHandler)`) and call `eventsHandler.EventDetail(ctx, id)` after its transaction commits; it returns the organizer view (drafts included) and does no access check.
3. **Merge conflicts to expect.** `cmd/api/main.go` (`events.NewHandler()` → `events.NewHandler(eventsSvc)` next to step 09's `publishHandler` and `inventoryHandler` lines) and `backend/sqlc.yaml` (step 09 adds `publishdb`, maybe `inventorydb` entries after the same block). Both are additive.
4. **Publishing must lock the event with the same query shape** (`SELECT ... FOR UPDATE` on `events`) so it serializes with `updateEvent` and `setEventTiers`; then a tier change can never race a publish.
5. **Tests that publish with SQL** (`publish` in `service_test.go`, `publishEvent` in `events_test.go`) set `status`, `published_at` and `seat_total` only; after step 09 they can switch to the real publish, but they remain valid as they are.

## Follow-ups

- Step 09: implement `SeatAvailability` in inventory and wire it; use `Handler.EventDetail` in the publish response.
- Step 10 (frontend catalogue) uses `GET /events` and `GET /events/{id}` as built here; `server_time` is there for countdowns.
- Idempotency for `POST /org/events` when the idempotency module lands.
- Consider a migration adding `venue_id` to `event_section_tiers` with composite foreign keys, so the database enforces "section of the event's venue".

## Integration (done by the lead)

- Rebased onto the finished step 07; the only conflicts were the handler wiring in `cmd/api/main.go` and the `sqlc.yaml` entries, both additive.
- Steps 07 and 08 each declared an `errorFields` API test helper; one copy now lives in `cmd/api/helpers_test.go` (it also checks the code is `VALIDATION_FAILED`).
- Shared docs updated from the notes above: spec 7.2 (update and tier changes lock the event row), conventions 2.1 (the read-only venue tables exception), roadmap, docs index, ADR index, architecture.
- In step 09: `SeatAvailability` is wired to the inventory service, `Handler.EventDetail` renders the publish response, and the main API test publishes through the API. The Windows `DOCKER_HOST` problem from "Found while building" is fixed in `task test:go` there.