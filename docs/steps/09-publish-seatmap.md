# Step 09 — Publish and seat map

- **Branch:** `step/09-publish-seatmap`
- **Phase:** 2 (Catalogue)
- **Built in parallel with:** steps 07 (venues), 08 (events) and 10, against the contracts in `38f29f4`, `a26c8ed`, `b10ec6f`

## Goal

Turn a draft into a sellable event: publishing creates every seat in one transaction, and two public reads show buyers which tier each seat is sold at (immutable, cached for a day) and the live status of every seat (a snapshot the realtime diffs of step 25 will build on). Large responses are gzip-compressed.

## What was built

| Path | Contents |
|---|---|
| `backend/api/openapi.yaml` | `getEventSeatMap`: optional `If-None-Match` header and a `304` response (contract refinement, see Decisions); `publishEvent` description names its error cases |
| `backend/db/queries/events_publish.sql` → `internal/events/publishdb` | Lock the event, unmapped sections, tier count, venue seat count, transaction-local statement timeout, the seat `INSERT ... SELECT`, conditional publish update, seat map reads; two interim event-detail queries |
| `backend/db/queries/inventory.sql` → `internal/inventory/inventorydb` | The one-statement seat snapshot, sold-out check |
| `backend/internal/events/publish_service.go` | `PublishService.Publish`, `PublishService.SeatMap`, the seat map ETag |
| `backend/internal/events/publish_handler.go` | `PublishHandler` (publish, seat map with 200/304), `EventDetailReader` interface |
| `backend/internal/events/publish_errors.go` | `EVENT_NOT_PUBLISHABLE` (new code) and the other publish / seat map errors |
| `backend/internal/events/publish_detail.go` | **Interim** `EventDetailReader` until step 08's handler is merged (delete at integration) |
| `backend/internal/inventory/` | `service.go` (`Snapshot`, `SoldOut`), `handler.go` (`GetSeatStatus`), `errors.go`, `doc.go` updated |
| `backend/internal/platform/httpx/gzip.go`, `etag.go` | `Gzip(minBytes)` middleware, `ETagMatch` |
| `backend/internal/seatfixture/` | SQL fixtures for tests: venues of any size via `generate_series`, drafts, tiers, mappings, published events |
| `backend/cmd/api/` | Real handlers wired (`main.go`), `Gzip(1024)` in the global chain (`routes.go`), API tests (`seats_test.go`) |
| `backend/sqlc.yaml` | `publishdb` and `inventorydb` entries |
| Docs | this log, ADR-0016, `modules/inventory.md`, `modules/platform.md` (httpx: gzip, ETags), `spec.md` 8.10 and 16.3 |

`events/publish_placeholder.go` is deleted; no `errNotImplemented` / `errPublishNotImplemented` remains in step 09's files (the ones left in `events/handler.go` belong to step 08).

## Decisions

| Decision | Why | Where |
|---|---|---|
| Publish is one transaction: lock event (order 3) → owner/admin → DRAFT → `starts_at > now()` → every section mapped → ≥ 1 tier → one `INSERT ... SELECT` → conditional update | No published event without seats, no seats of a draft; concurrent publishes serialize on the row lock and the loser gets `EVENT_NOT_EDITABLE` | `publish_service.go`, `events_publish.sql` |
| Another organizer gets `FORBIDDEN`, not `NOT_FOUND` | Spec 16.3: FORBIDDEN for "not the owner (for organizer resources)"; customers are refused by `identity.Require` before any read | `publish_service.go` |
| A started event, or one without tiers, is `EVENT_NOT_PUBLISHABLE` (no details); unmapped sections add `details.sections` in venue order | One code for "this draft is incomplete"; `EVENT_NOT_EDITABLE` stays "not a draft" | `publish_errors.go`, spec 16.3 |
| Inserted seat count must equal `venues.seat_count`, else roll back (internal error) | Guards against a tiers change racing the publish (if step 08 does not lock the event) and against a wrong venue count; publishing part of a venue would be worse than failing | `publish_service.go` |
| **Keep all three foreign keys on `event_seats`; raise `statement_timeout` to 30 s for the publish transaction only** | The FK checks are 80% of the publish time and brought a 20,000-seat publish within reach of the 5 s api limit | **ADR-0016** |
| **Seat snapshot built inside Postgres** (`string_agg` / `array_agg` in one statement that also reads the event status and `now()`) instead of one row per seat + `strings.Builder` | Measured: 16–24 ms and 37 allocations vs 42–155 ms and ~40,000 allocations for 20,000 seats; also makes `as_of` exactly the read time. Deviates from the brief's "strings.Builder" on purpose | `inventory.sql`, `modules/inventory.md` |
| Seat map ETag = hash of (format version, event id, `published_at`) | The content is fixed at publish, so the ETag is known after one single-row query, and a matching `If-None-Match` skips reading 20,000 rows. Bumping `seatMapFormat` invalidates cached copies after a format change | `publish_service.go` |
| **Contract refinement:** `If-None-Match` + `304` on `getEventSeatMap` | A strong ETag is only useful with conditional requests; after `max-age` (1 day) a client revalidates for ~1 KB instead of 52 KB. Only my own operation changed | `openapi.yaml` |
| Seat map `Cache-Control: public, max-age=86400`; status `no-store` | Immutable vs stale within moments | handlers |
| Gzip: level 1, 1 KB minimum, inside `AccessLog`, outside `Recover`; `Vary: Accept-Encoding` on every response | Level 1 vs 6 on a mid-sale snapshot: 19.8 KB in 0.30 ms vs 17.4 KB in 0.72 ms. Access log then logs wire bytes; a panic's 500 is an ordinary response to the middleware | `gzip.go`, `routes.go` |
| Gzip weakens strong ETags (`W/"..."`) on compressed bodies; `ETagMatch` compares weakly | Compressed bytes differ, and a strong validator promises identical bytes (nginx does the same). If-None-Match must use weak comparison anyway, so revalidation keeps working | `gzip.go`, `etag.go` |
| Interim `EventDetailReader` in the events package (not in `cmd/api`) | `cmd/api` may not contain SQL; a minimal mapping with its own two queries is easy to delete in one piece | `publish_detail.go` |
| Separate `seatfixture` package for SQL fixtures | Three test packages (events, inventory, cmd/api) need the same 20,000-seat venues; venue and event endpoints are placeholders in this branch | `internal/seatfixture` |
| Every identifier in the shared `events` package carries `Publish`/`SeatMap`/`publish` (types, errors, constants, test helpers) | Step 08 writes the same package in parallel; avoids compile clashes at merge | `publish_*.go` |

## Found while building

1. **Publishing 20,000 seats took 3.5 s, not "a fraction of a second"** (spec 8.10). `EXPLAIN ANALYZE` showed the insert itself at ~0.5 s and three FK trigger lines of 0.7–0.8 s each (60,000 checks). Dropping FKs in a scratch database confirmed it (table in ADR-0016). That was within 1.5 s of the api's 5 s statement timeout → ADR-0016. A test with a 50 ms pool limit proves the override works and stays local to the transaction; a mutation (removing the override) makes it fail with `SERVICE_BUSY`.
2. **One row per seat was slow and allocation-heavy:** ~40,000 allocations per 20,000-seat read (two per row inside pgx/sqlc scanning, even with one-byte status strings). Aggregating in Postgres removed them.
3. **Comparing whole status bodies in a test failed** because `as_of` differs between requests; the test now compares `status` and `versions`.
4. **An all-`AVAILABLE` snapshot compresses to 0.3%**, which flatters gzip. The size test now also measures a randomised mid-sale mix (45% sold, 5% held, versions 0–11): 31%.
5. **The first timing of HTTP requests included the test's own spec validation** of a 20,000-element array (~80 ms); timings now cover the round trip only.
6. **A seat-count guard also catches a wrong `venues.seat_count`** (tested): the publish fails as an internal error and leaves the draft untouched.

## How to verify

```powershell
git switch step/09-publish-seatmap
task check
cd backend
go test ./internal/events/ ./internal/inventory/ ./cmd/api/ -run "TwentyThousand" -v   # the measurements below
```

Manual (after integration with steps 07/08, which provide venues and drafts through the API): publish a draft as its organizer, then

```powershell
curl.exe -s -D - http://localhost:8080/api/v1/events/<id>/seatmap -o NUL                         # Cache-Control, strong ETag
curl.exe -s -D - -H 'If-None-Match: "<etag>"' http://localhost:8080/api/v1/events/<id>/seatmap   # 304
curl.exe -s -D - --compressed http://localhost:8080/api/v1/events/<id>/seats/status -o NUL       # Content-Encoding: gzip, no-store
```

## Results when this step was built

Machine: Windows 11, Docker Desktop, Postgres 19 (testcontainers, `fsync=off`). Times vary with load; ranges are from several runs.

| Check | Result |
|---|---|
| `task check` | pass (gen:check, lint 0 issues, typecheck, build, all Go and frontend tests, compose check) |
| `internal/events` | 20 tests (publish rules, permissions, atomicity, concurrency, 20k timing, timeout override, seat map, handler with fake reader, interim reader) |
| `internal/inventory` | 6 tests (snapshot contents, cancelled, not found, 20k timing, sold out, handler) |
| `internal/platform/httpx` | 12 new gzip / ETag tests (compressed and not, Accept-Encoding variants, small bodies, HEAD, 204/206/304, errors, sniffing, flush, pool reuse, real server + `ResponseController`, ETag weakening) |
| `cmd/api` | 2 new API tests in `seats_test.go`; every response (including 304s and gzip responses after decompression) checked against the spec |
| Publish, 20,000 seats (service) | 2.6–3.5 s |
| Publish, 20,000 seats (`POST` over HTTP) | 1.5–3.0 s |
| Publish insert breakdown (ADR-0016) | insert alone 0.44–0.52 s; with the three FKs 2.7–3.7 s |
| Snapshot, 20,000 seats (service) | 16 ms, 37 allocations (row-per-seat version: 42–155 ms, ~40,000 allocations) |
| `GET /seats/status`, 20,000 seats, round trip | ~12–13 ms (median of 5) |
| `GET /seatmap`, 20,000 seats, round trip | ~17 ms (median of 5) |
| Status size, just published | 60,115 B → 209 B with gzip (0.3%) |
| Status size, mid-sale | 63,488 B → 19,866 B with gzip (31.3%) |
| Seat map size | 52,456 B → ~870 B with gzip (1.7%); a revalidation is a 304 with no body |
| gzip level 1 vs 6 (mid-sale status, standalone benchmark) | 19.8 KB / 0.30 ms vs 17.4 KB / 0.72 ms |

## Review checklist

- [ ] ADR-0016: keeping the FKs and the transaction-local 30 s statement timeout. Agree, or prefer dropping the `event_id` / venue-seat FKs?
- [ ] `PublishService.Publish`: check order, the seat-count guard, the conditional update.
- [ ] Lock comments in `events_publish.sql` (`LockEventForPublish`: events row, position 3).
- [ ] The snapshot query (`GetSeatSnapshot`) and the decision to aggregate in Postgres instead of `strings.Builder`.
- [ ] Contract refinement: `If-None-Match` + `304` on the seat map (step 07's venue layout could do the same).
- [ ] Gzip: placement in the chain, ETag weakening, level 1, 1 KB threshold.
- [ ] `EVENT_NOT_PUBLISHABLE` for "already started" (instead of a separate code).
- [ ] The interim `publish_detail.go` is clearly temporary and deleted at integration.

## Known limits

- **Not done: demo events in the seed** (roadmap item for this step). The seed command belongs to step 07 and is not in this branch; see integration note 6.
- Publishing a 20,000-seat event takes seconds on a developer machine (ADR-0016); not measured on Linux yet.
- No holds yet: seats are `AVAILABLE` until step 11; `HELD`/`SOLD` exist only in tests.
- The status snapshot is not gated by admission yet (waiting room) and not cached in Redis yet (step 25).
- The seat map still reads one row per seat (20,000 UUIDs, ~17 ms); fine because it is cached for a day and revalidated with 304, and could be aggregated like the snapshot if it ever matters.
- `seat_idx` values are assumed to run `0..n-1` without gaps (guaranteed by step 07's import, not by a constraint).
- The interim event detail does not derive `SOLD_OUT` and applies no visibility rules (only used right after a successful publish).

## Follow-ups

- Step 11 (holds): the first writes of `event_seats` in the inventory module.
- Step 25 (realtime): snapshot + versioned diffs; the Redis snapshot cache.

## Integration notes for the lead

**1. Publish response (EventDetailReader).** Step 08's `*events.Handler` implements `EventDetail(ctx context.Context, id uuid.UUID) (apigen.EventDetail, error)`. In `cmd/api/main.go`, build the events handler first and pass it:

```go
eventsH := events.NewHandler(/* step 08's deps */)
api := server{
    eventsHandler:  eventsH,
    publishHandler: events.NewPublishHandler(events.NewPublishService(database, logger), eventsH),
    ...
}
```

Then delete `backend/internal/events/publish_detail.go` and the two queries under "Interim event details" at the end of `db/queries/events_publish.sql`, run `task gen` (removes `GetInterimEventDetail`, `ListInterimSectionTiers` from `publishdb`), and delete `TestInterimEventDetails_RendersThePublishedEvent` in `publish_handler_test.go`. `ListEventTiers` in `publishdb` stays (the seat map uses it). If step 08's `EventDetail` enforces visibility (e.g. drafts only for their owner), publish is fine: the caller is the owner or an admin.

**2. Sold out (SeatAvailability).** `*inventory.Service` has exactly `SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error)`. Create the inventory service once and pass it to both:

```go
inventorySvc := inventory.NewService(database)
eventsSvc := events.NewService(database, inventorySvc /* as events.SeatAvailability */, ...)
inventoryHandler: inventory.NewHandler(inventorySvc),
```

**3. Step 08 must lock the event row when changing tiers.** `SetEventTiers` should take `SELECT ... FROM events WHERE id = $1 FOR UPDATE` (lock order 3) and re-check `DRAFT` inside its transaction, so it serializes with publish. Without it, a tiers change racing a publish can make the seat insert miss sections; publish then fails safely (seat-count guard) instead of publishing a partial venue, but the organizer sees a 500.

**4. Name clashes to watch in package `events`.** Everything of step 09 is prefixed (`PublishService`, `PublishHandler`, `Published`, `SeatMap`, `SeatMapTier`, `EventDetailReader`, `ErrPublish*`, `ErrEventNotPublishable`, `ErrSeatMapNotFound`, unexported `publish*` / `seatMap*` names, test helpers `newPublishWorld`, `publishAs`, `publishExec`, `publishQueryInt`, `publishEventStatus`, `fakeEventDetails`). Step 08 should not define those. `PublishHandler` and `Handler` may be merged later; `server.go` already embeds both.

**5. Shared doc changes for the lead to merge:**
- `docs/modules/events.md` (written by step 08) — add this section:

  > **Publishing and the seat map** (step 09; `publish_*.go`, `db/queries/events_publish.sql` → `publishdb`).
  > `POST /org/events/{id}/publish` (owner or admin): one transaction locks the event (order 3), requires DRAFT (`EVENT_NOT_EDITABLE`), a future start, a tier for every venue section (`EVENT_NOT_PUBLISHABLE`, `details.sections`) and at least one tier, inserts every seat with one `INSERT ... SELECT` (AVAILABLE, version 0, the section's tier), checks the count against `venues.seat_count` and sets PUBLISHED, `seat_total`, `published_at`. Runs with a transaction-local 30 s statement timeout (ADR-0016). Answers with the EventDetail through `EventDetailReader`.
  > `GET /events/{id}/seatmap` (public; published or cancelled): tiers in sort order and `seat_tier[i]` = index of seat i's tier; `Cache-Control: public, max-age=86400`; strong ETag from (format version, event id, `published_at`); `If-None-Match` → 304 without reading seats.
  > The events module reads `venues`, `venue_sections` and `venue_seats` in these queries and never writes them.
  > Tests: `publish_service_test.go`, `publish_handler_test.go`, `cmd/api/seats_test.go`.
- `docs/adr/README.md`: add ADR-0016.
- `docs/roadmap.md`: step 09 status.
- `docs/architecture.md` / `docs/runbook.md`: nothing required; optionally mention gzip in the request path (`RequestID → AccessLog → Gzip → Recover → Router`).
- `docs/conventions.md`: nothing required. Possible addition: "a long statement in a request may raise `statement_timeout` for its own transaction with `set_config(..., true)`, with an ADR" (ADR-0016 is the first case).
- `docs/spec.md` was edited by this step: 8.10 (rewritten with the checks, timings, reads) and 16.3 (`EVENT_NOT_PUBLISHABLE`). Nothing else.

**6. Seed (step 07's seed command).** The demo events (normal and high-demand, spec 6.9) still need to be added: create drafts with tiers on the seeded 2,000- and 20,000-seat venues and publish them through `events.PublishService` (or the API) so they get seats. Publishing the 20,000-seat event takes seconds.

**7. Merging `openapi.yaml` and generated code.** Step 09 changed only its own `getEventSeatMap` / `publishEvent` blocks; after merging the YAML, regenerate (`task gen`) instead of merging `apigen.gen.go` / `schema.gen.ts` by hand. Same for `sqlc.yaml`: keep every module's `sql:` entry.

## Integration (done by the lead)

Steps 07–10 were built in parallel and joined on this branch. Changes after the agent's commits:

| Change | Where |
|---|---|
| Publish answers with the events `Handler`'s `EventDetail`; `publish_detail.go`, its two "Interim" queries and their test are deleted; `var _ EventDetailReader = (*Handler)(nil)` checks the fit | `cmd/api/main.go`, `publish_handler.go` |
| The inventory service is created once and passed to the events service as `SeatAvailability` and to the inventory handler; `cmd/api/server.go` checks `var _ events.SeatAvailability = (*inventory.Service)(nil)` | `cmd/api` |
| `publish_errors.go` merged into `errors.go`: one `ErrEventNotFound` (was also `ErrPublishEventNotFound` and `ErrSeatMapNotFound`) and one `ErrNotEventOwner` for the whole module; `ErrPublishNotDraft` now derives from `ErrEventNotEditable` | `internal/events/errors.go` |
| New API test walking import venue → create event → tiers → publish (first refused with `EVENT_NOT_PUBLISHABLE`) → list → seat map, layout, status → sold out, through the API only | `cmd/api/catalogue_test.go` |
| Step 08's main API test publishes through the API instead of SQL | `cmd/api/events_test.go` |
| Demo events in the seed: four published (one high-demand on the 20,000-seat stadium) and a draft, through the events services as the organizer | `cmd/seed/events.go` |
| `task test:go` sets `DOCKER_HOST` on Windows when unset (the testcontainers detection problem found in step 08) | `Taskfile.yml` |
| Shared docs: events module guide (publishing section), roadmap, docs index, ADR index, architecture (gzip in the request path, inventory, seatfixture), runbook (demo events, troubleshooting row), conventions (statement timeout rule) | `docs/` |

Measured at integration against the local Compose database: `task seed` on an empty database took about 5 s in total; publishing the 2,000-seat events took about 0.2 s each and the 20,000-seat event 1.9 s. `task check` passed with `DOCKER_HOST` unset in the shell.