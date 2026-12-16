# Step 07 — Venues

- **Branch:** `step/07-venues`
- **Phase:** 2 (Catalogue)

## Goal

Organizers import venue layouts (sections, rows, seats with coordinates) and read them back; anyone can fetch a layout to draw a seat map; other modules get a read API. Plus the demo seed: admin, organizer, customers, a 2,000-seat and a 20,000-seat venue, created through the services so they pass the same rules as API data.

## What was built

| Path | Contents |
|---|---|
| `backend/db/queries/venues.sql` | Insert venue, insert all sections in one statement (`unnest ... WITH ORDINALITY`), bulk-insert seats with `COPY` (`:copyfrom`), list venues, get venue, sections with seat counts, section names, layout seats in `seat_idx` order |
| `backend/sqlc.yaml` | `venuesdb` package (same options as `authdb`) |
| `backend/internal/venues/` | `validate.go` (input types, all import rules, `details.fields` by JSON path, capped), `service.go` (`Import` in one transaction, `List`, `Get`, `Venue` read API, `Layout`), `handler.go` (strict handlers, cache headers), `errors.go`; unit and integration tests |
| `backend/internal/auth/` | `CreateUser(ctx, email, password, role)` (any role, no session; for trusted callers) and `UserByEmail`; `ErrUserNotFound`. Registration still creates customers only |
| `backend/cmd/seed/` | `go run ./cmd/seed demo`: seven users, "Demo Arena" (2,000 seats, four blocks), "Mega Stadium" (20,000 seats, two tiers of ten arced sections); idempotent; layout generators in `layouts.go` |
| `backend/cmd/api/main.go` | Real venues handler and service wired in |
| `backend/cmd/api/routes.go` | Fix: malformed path/query/cookie parameters are authenticated first and reported with `details.fields` (see Found while building) |
| `backend/cmd/api/venues_test.go`, `routes_test.go` | API tests over HTTP (every response checked against the spec); parameter error mapping |
| `Taskfile.yml` | `task seed` |
| `.env.example` | `SEED_PASSWORD` |
| Docs | this log, `modules/venues.md`, ADR-0014, spec 6.2 |

The contract (migration 000003, the four operations and their schemas) is unchanged.

## Decisions

| Decision | Why | Where |
|---|---|---|
| The service validates every rule, including the schema's limits; a test keeps the Go limits equal to the spec's | The seed imports without HTTP; internal callers must not bypass the rules | ADR-0014, `TestLimitsMatchTheOpenAPISpec` |
| Section names unique ignoring case and spaces (stricter than the database's exact `UNIQUE`) | "Floor" and "floor" would confuse buyers and tier mapping | `validate.go` |
| A row label may appear in several rows of a section if the seat numbers differ | A row split by an aisle is common; the rule in the brief is (row, number) unique | `TestValidate_AllowsARowSplitByAnAisle` |
| Names and labels are stored trimmed; control characters refused | Postgres rejects NUL in `text`, which would have been a 500 | `validate.go` |
| At most 50 field errors, the rest counted in `details.omitted_fields` | A broken 20,000-seat file must still give a readable answer | `TestValidate_CapsTheNumberOfReportedFields` |
| Seats by `COPY` in the same transaction as venue and sections | One round trip; all-or-nothing | ADR-0014, `TestImport_RollsBackEverythingWhenSeatsFail` |
| Unique violations that slip past validation map to `VALIDATION_FAILED` by constraint name | Constraints are the last line of defence; never a 500 | `duplicateOr` |
| Layout: `Cache-Control: public, max-age=31536000, immutable`, `ETag: "layout-v1-<id>"` | Layouts never change; the ID identifies the bytes; `v1` covers a future format change | ADR-0014 |
| `Venue(ctx, id)` checks no caller; `Get` adds the role check | Internal read API for events; the HTTP endpoint is organizer-only | `service.go` |
| Seed acts as the admin (principal in the context) and goes through `venues.Service.Import` | Same role check and validation as the API; `created_by` = admin | `cmd/seed/main.go` |
| Seed refuses to continue if `admin@ticketrush.test` exists without the admin role | Importing "as admin" for a customer account would be dishonest | `TestSeedDemo_RefusesAnAdminAccountThatIsNotAdmin` |
| Seed layouts use 10 units between seats and 12 between rows, stage at the top | One scale for both venues; arcs need sub-seat precision to round without collisions | `layouts.go` |
| Seed reads `SEED_PASSWORD` itself rather than through `platform/config` | Only the seed uses it; avoids touching the shared config struct | `cmd/seed/main.go` |

## Found while building

1. **Malformed path parameters skipped authentication.** oapi-codegen's std-http wrapper parses path, query and cookie parameters *before* it runs the middlewares (auth, validator). `GET /org/venues/not-a-uuid` without a token therefore answered 400, not 401, and every malformed parameter came back without `details.fields`. `venueId` is the contract's first path parameter, which is why nobody saw it before. Fixed in `cmd/api/routes.go`: the generated server's `ErrorHandlerFunc` runs the auth middleware first, then reports `path.<name>` / `query.<name>` / `cookie.<name>`. Tested (`TestVenuesAPI/a_malformed_venue_id...`, `TestParameterError`). This affects every later module with path parameters.
2. **A 20,000-seat import takes about 1.5 s, mostly foreign-key checks.** `EXPLAIN ANALYZE` of a 20,000-row insert: 668 ms in `venue_seats_venue_id_fkey`, 702 ms in `venue_seats_section_fkey`, of 1.8 s total (about 33 µs per check on Docker Desktop). The first FK is implied by the second. Not changed (agreed migration; imports are rare); recorded in the module guide and ADR-0014.
3. **sqlc cannot analyse multi-argument `unnest(a, b)`**: "function unnest(unknown, unknown) does not exist". Sections are inserted with single-array `unnest(...) WITH ORDINALITY` instead, deriving `sort_order` from the position.
4. **gosec G115** flags `int → int32` conversions for the sqlc parameters. Instead of six suppressions, one `toInt32` helper with a bounds check (values are already bounded by validation).

## How to verify

```powershell
git switch step/07-venues
task check
task up; task migrate:up; task seed      # run task seed twice: the second run skips everything
task api
```

Then by hand (runbook 5b style, with `curl.exe`): log in as `organizer@ticketrush.test` / `ticketrush-demo-password`, `GET /api/v1/org/venues`, `GET /api/v1/org/venues/{id}`, and without a token `GET /api/v1/venues/{id}/layout` (check `Cache-Control` and `ETag`). As `customer1@ticketrush.test`, `GET /api/v1/org/venues` must be 403.

## Results when this step was built

| Check | Result |
|---|---|
| `internal/venues` | 19 tests (9 unit, 10 integration; the JSON-path table has 19 cases), none skipped |
| 20,000-seat import (integration test, Docker Desktop on Windows) | validation 15–25 ms; whole import 1.37–2.06 s over four runs; layout read 87–234 ms |
| 20,000-seat import over HTTP (API test) | request body 618 KB (under the 1 MiB limit); `POST` 2.9 s including the test client's spec check of the response; layout response 388 KB |
| Transaction rollback | a COPY failing on `venue_seats_section_row_number_key` leaves 0 venues, 0 sections, 0 seats |
| `internal/auth` | 3 new tests (`CreateUser` with each role, bad input incl. database email check, `UserByEmail`); 36 in total |
| `cmd/seed` | 10 tests: exact counts (2,000 and 20,000, stored and counted), layouts pass `venues.Validate`, idempotency (second run creates nothing), partial re-seed, wrong-role admin refused, seeded users log in with `SEED_PASSWORD` |
| `cmd/api` | 4 new tests: roles (401/403), import, list (newest first), get, public layout with cache headers, 404s, malformed IDs (401 before 400 on protected routes), schema and service validation errors, 20,000 seats; every response checked against the spec |
| Manual: `cmd/migrate up` + `cmd/seed demo` twice + `cmd/api` against a throwaway Postgres 19 container | seed 5.8 s cold (incl. `go run` compile), Mega Stadium import 1.63 s; second run all "exists, skipped"; layout of the stadium 376,149 bytes in ~90 ms server time with the expected headers; `seed nonsense` exits 1 with usage |
| `golangci-lint` | 0 issues, no new suppressions |
| `task check` | pass: gen:check, Go lint 0 issues, frontend lint/typecheck/41 tests, build, `go test ./...` (16 packages ok, none failed), compose check. A first run stopped at `lint:go` only because another worktree's golangci-lint held its global lock; the rerun passed |

## Review checklist

- [ ] `validate.go`: every rule in the table of `modules/venues.md`, and the messages a user would see.
- [ ] `Service.insert`: venue → sections → seats in one `WithTx`; the counts checked after each insert.
- [ ] The layout cache headers and the ETag format (ADR-0014): are you happy to commit to "layouts never change"?
- [ ] `cmd/api/routes.go` parameter-error fix: auth runs before the parameter error, and the field keys.
- [ ] `auth.CreateUser` / `UserByEmail`: no caller check, by design (trusted callers only).
- [ ] The seed layouts look like venues (draw them once the seat map exists, step 10+).
- [ ] Known limits in `modules/venues.md` (FK cost, no 304, no compression, no pagination, no idempotency key yet).

## Known limits

See `docs/modules/venues.md`: imports spend most of their time in a redundant FK check; no `304`; no compression; no pagination of the venue list; no `Idempotency-Key` on import yet; venue names are not unique (the seed must not run twice at the same moment); no endpoint to rename a venue. The seed does not reset passwords of existing users when `SEED_PASSWORD` changes.

## Follow-ups

- Step 08 (events): read venues through `venues.Service.Venue`; add a venues service method that returns every seat's ID and `seat_idx` for publishing (one ordered query) rather than reading `venue_seats` from events.
- Seed: demo events (normal and high-demand) and load-test customers with tokens (spec 6.9) when events exist.
- Consider dropping `venue_seats_venue_id_fkey` (implied by `venue_seats_section_fkey`) in a later migration if import time matters.
- Response compression for large JSON (layout 376 KB).

## Integration notes for the lead

Shared files this step did **not** edit; suggested changes:

| File | Suggested change |
|---|---|
| `docs/roadmap.md` | Step 07 done |
| `docs/README.md` | Link `modules/venues.md` |
| `docs/adr/README.md` | Add ADR-0014 "Venue import: validation in the service, seats by COPY, layouts cached by venue ID" |
| `docs/architecture.md` | venues module built; `cmd/seed` exists |
| `docs/runbook.md` | `task seed` (after `task migrate:up`; idempotent; demo logins `admin@`, `organizer@`, `customer1..5@ticketrush.test` with `SEED_PASSWORD`, default `ticketrush-demo-password`); in 5b, an example layout request |
| `docs/conventions.md` | Optional: note that the generated std-http server parses parameters before middlewares, and that `routes.go` handles it (so later steps do not re-fix it) |
| `docs/modules/auth.md` | `CreateUser` / `UserByEmail` for trusted callers; the "Known limits" line "Admins and organizers are created by the seed command (step 07)" is now true |
| `docs/modules/platform.md` | Optional: under oapi, mention parameter errors keyed `path.<name>` etc. also come from `cmd/api/routes.go` |

Shared code this step changed (merge carefully with parallel steps):

- `backend/cmd/api/routes.go`: the `ErrorHandlerFunc` (auth first, then `parameterError`). Any step that also touches this function should keep both behaviours.
- `backend/cmd/api/main.go`: one line (`venues.NewHandler(venues.NewService(database, logger))`).
- `backend/sqlc.yaml`: a new `sql:` entry appended after `auth`; other steps append theirs too, so expect a trivial conflict.
- `Taskfile.yml`: `seed` task added before `migrate:new`.
- `.env.example`: `SEED_PASSWORD` appended at the end.
- `backend/internal/auth/service.go`, `errors.go`: two new methods and one error, no behaviour change to existing ones.

Spec: section 6.2 now lists the columns migration 000003 actually has (`seat_count`, `width`, `height`, `updated_at`, the `sort_order` unique) and the import rules. Spec 16.2 still marks `POST /org/venues` as needing `Idempotency-Key` and calls `O` "owner of the resource"; the contract has no idempotency key yet and venues are shared (not owned), so 16.2 may want a note.

## Integration (done by the lead)

Steps 07–10 were built in parallel; these changes were made when they were joined:

- Shared docs updated from the notes above: roadmap, docs index, ADR index, architecture (seed, venues module, parameter errors in the request path), runbook (`task seed`, section 4b "Demo data", a layout example in 5b), `modules/auth.md` (`CreateUser`, `UserByEmail`), spec 16.2 (venues are shared; `Idempotency-Key` is enforced from step 12).
- Step 08 also declared an `errorFields` test helper; the two copies became one in `cmd/api/helpers_test.go` (step 08 branch).
- Demo events were added to the seed in step 09, and the Windows testcontainers fix (`DOCKER_HOST` in `task test:go`) in step 09 too.
- Not changed: the redundant `venue_seats_venue_id_fkey` noted under "Found while building" stays; dropping it is a possible optimisation, not a correctness issue.