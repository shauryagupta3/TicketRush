# Module: venues

Venue layouts: sections, rows and seats with drawing coordinates. Imported once, never changed, read by organizers, by the public seat map and (from step 08) by the events module.

- **Code:** `backend/internal/venues/`
- **Owns tables:** `venues`, `venue_sections`, `venue_seats` (migration 000003)
- **Queries:** `backend/db/queries/venues.sql` → `internal/venues/venuesdb`
- **Decisions:** ADR-0014 (validation in the service, COPY, ID-derived caching)
- **Spec:** 6.2 (tables and rules), 16.2 (endpoints), 16.3 (errors)

## Endpoints

| Operation | Security | Who | Success | Errors |
|---|---|---|---|---|
| `POST /org/venues` (`importVenue`) | bearer | organizer, admin | 201 `Venue` | `VALIDATION_FAILED` (`details.fields`), `UNAUTHENTICATED`, `FORBIDDEN` |
| `GET /org/venues` (`listVenues`) | bearer | organizer, admin | 200 `VenueList`, newest first | `UNAUTHENTICATED`, `FORBIDDEN` |
| `GET /org/venues/{venueId}` (`getVenue`) | bearer | organizer, admin | 200 `Venue` with sections in sort order and per-section seat counts | `NOT_FOUND`, `FORBIDDEN`, `VALIDATION_FAILED` (`path.venueId`) |
| `GET /venues/{venueId}/layout` (`getVenueLayout`) | public | anyone | 200 `VenueLayout` + `Cache-Control: public, max-age=31536000, immutable` + `ETag: "layout-v1-<id>"` | `NOT_FOUND`, `VALIDATION_FAILED` (`path.venueId`) |

Venues are a shared catalogue: every organizer sees every venue and may build events on any of them.

### The layout format

Columns, not one object per seat: element `i` of `seat_section`, `seat_row`, `seat_number`, `seat_x`, `seat_y` describes the seat with `seat_idx = i`; `seat_section` indexes `sections` (names in sort order). For the 20,000-seat demo stadium that is 376 KB of JSON, served in about 90 ms on the development machine. The seat-status arrays of later steps use the same index, so the frontend joins them by position.

Coordinates are integers in arbitrary units (0–100,000); `width` and `height` are the largest `x` and `y` plus one, so the frontend can scale the bounding box to the screen. The seed layouts use 10 units between seats and 12 between rows, stage at the top (small `y`).

## Files

| File | Contents |
|---|---|
| `handler.go` | Strict handlers: API types ↔ service; the layout cache headers |
| `service.go` | `Import`, `List`, `Get`, `Venue`, `Layout`; the import transaction |
| `validate.go` | `NewVenue` input types, `Validate`, the limits, `details.fields` building |
| `errors.go` | `ErrVenueNotFound` |
| `venuesdb/` | sqlc output (do not edit) |

## Rules and how they are enforced

| Rule | Where | Test |
|---|---|---|
| Only organizers and admins import, list and read venues | `identity.Require` in the service | `TestImport_OnlyOrganizersAndAdmins`, `TestVenuesAPI/customers_are_forbidden` |
| At most 20,000 seats per venue | `validate` (counted first, before any per-seat work) | `TestValidate_SeatLimit`, `TestVenuesAPI_TwentyThousandSeats` |
| Section names unique, ignoring case and surrounding spaces | `validate`; the database's `venue_sections_venue_id_name_key` is exact-match only | `TestValidate_ReportsProblemsByJSONPath/section_names_...` |
| (row label, seat number) unique within a section; a row label may repeat for a row split by an aisle | `validate` + `venue_seats_section_row_number_key` | `.../same_seat_twice_in_a_row`, `TestValidate_AllowsARowSplitByAnAisle` |
| No two seats at the same (x, y) anywhere in the venue | `validate` | `.../two_seats_at_one_position,_across_sections` |
| Names, city, address and row labels are trimmed, non-empty (address may be empty), within length limits, without control characters | `validate` + CHECK constraints | `TestValidate_ReportsProblemsByJSONPath`, `TestValidate_ExactlyAtTheLengthLimitsIsFine` |
| The limits in Go equal the limits in the OpenAPI schema | `TestLimitsMatchTheOpenAPISpec` reads the embedded spec | same |
| Problems are reported by JSON path (`sections.0.rows.2.seats.5.number`), at most 50, the rest counted in `details.omitted_fields` | `fieldErrors` | `TestValidate_CapsTheNumberOfReportedFields` |
| `seat_idx` = order of appearance (section, row, seat), 0..n−1 without gaps | `validate` builds the flat list; `UNIQUE(venue_id, seat_idx)` | `TestImport_StoresVenueSectionsAndSeats`, `TestImport_TwentyThousandSeats` (checks all 20,000) |
| Venue, sections and seats are written all or nothing | one `db.WithTx`; seats by `COPY` | `TestImport_RollsBackEverythingWhenSeatsFail` |
| A unique violation that slipped past `validate` is still a 400, not a 500 | `duplicateOr` maps the named constraints | same |
| Layouts never change, so they may be cached for a year | no update queries exist; the ETag is derived from the ID | `TestVenuesAPI/the_layout_is_public_and_cached_for_good` |

## How other modules use it

The events module (step 08) reads venues through the service, never through `venuesdb`:

```go
type venueReader interface {
    Venue(ctx context.Context, id uuid.UUID) (venues.Venue, error)
}

v, err := venueReader.Venue(ctx, venueID) // venues.ErrVenueNotFound (NOT_FOUND) if missing
for _, s := range v.Sections { /* s.ID, s.Name, s.SortOrder, s.SeatCount */ }
```

`Venue` checks no caller (it is internal); the calling module applies its own rules. `venues.Venue` carries `ID, Name, City, Address, SeatCount, Width, Height, CreatedAt, Sections`. Publishing an event (step 08+) will also need every seat's ID and `seat_idx` to create `event_seats`; that read does not exist yet and should be added here as a service method (one ordered query), not by reading `venue_seats` from the events module.

Trusted callers such as the seed command import with `Import` under an admin principal (`identity.With`), so seeded venues pass the same checks as API imports. `venues.Validate(NewVenue)` runs the checks without a database.

## Configuration

None of its own. A 20,000-seat import is one `COPY` statement inside `DB_STATEMENT_TIMEOUT` (5 s): it takes 1.4–2.0 s on Docker Desktop for Windows (see Known limits).

## Known limits

- **Import time is dominated by foreign-key checks**: `EXPLAIN ANALYZE` of a 20,000-row insert shows about 1.37 s of 1.8 s in the two per-row FK triggers (`venue_seats_venue_id_fkey`, `venue_seats_section_fkey`). The first is implied by the second (a section belongs to exactly one venue), so dropping it would almost halve the time. Not done: the migration is part of the agreed contract and imports are rare.
- **No `304 Not Modified`**: the layout sends a strong `ETag`, but the contract has no `If-None-Match` parameter or 304 response, so revalidation always gets the full body. With `immutable` browsers do not revalidate anyway; CDNs and proxies could.
- **No compression**: the 20,000-seat layout is 376 KB uncompressed. Response compression is a platform concern (not built yet).
- **No pagination on `GET /org/venues`** (spec 16 says lists use cursors): the contract returns every venue. Fine for a demo catalogue of a few venues.
- **No `Idempotency-Key` on import** (spec 16.2 marks it "Idem"): the idempotency module comes later; until then a retried import creates a second venue.
- **Venue names are not unique.** Two imports with the same name are two venues. The seed command uses the name to skip existing demo venues, so two seeds run at the same moment could both import one.
- **Editing name and address** (allowed by spec 6.2) has no endpoint yet.
