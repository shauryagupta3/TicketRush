# 0014. Venue import: validation in the service, seats by COPY, layouts cached by venue ID

- **Status:** Accepted
- **Date:** 2026-12-16
- **Step:** 07

## Context

A venue layout arrives as one JSON document of up to 20,000 seats and never changes afterwards. Three things had to be settled:

- where the rules live that the OpenAPI schema cannot express (unique section names, unique seats, free positions, the seat limit), given that the seed command imports the demo venues without going through HTTP;
- how 20,000 rows get into `venue_seats` quickly and all-or-nothing;
- how a 20,000-seat layout (hundreds of KB) is served to every visitor of a seat map without being rebuilt each time.

## Options and decisions

### Where validation lives

1. **Schema only; the seed imports over HTTP.** One copy of each limit, but the seed would need a running API, a login and the body limit, and any future internal caller would bypass the checks.
2. **The service validates everything, the schema keeps its limits too.** Each limit is written twice (YAML and Go); a test compares them.
3. **The service validates the input against the OpenAPI schema with kin-openapi.** One copy of each limit, but the domain module would depend on the HTTP contract and its JSON shape.

**Chosen: 2.** `venues.validate` checks everything (the schema's limits plus the cross-seat rules) and `TestLimitsMatchTheOpenAPISpec` reads the embedded spec so the two cannot drift. Over HTTP the schema still rejects malformed bodies first; the service's own messages use the same JSON paths (`sections.0.rows.2.seats.5.number`). Reports are capped at 50 fields (`details.omitted_fields` counts the rest) so a broken 20,000-seat file gives a readable answer.

### Writing the seats

1. **One `INSERT` per seat**: 20,000 round trips.
2. **Multi-row `INSERT ... SELECT unnest(...)`** with one array per column: one round trip, but pgx must build seven 20,000-element arrays and the statement is awkward in sqlc.
3. **`COPY` (pgx `CopyFrom`, sqlc `:copyfrom`)**: the protocol made for bulk loads, one round trip, typed by sqlc.

**Chosen: 3**, inside the same `db.WithTx` as the venue and section inserts, so a failure anywhere (including a constraint violation during the COPY) rolls back the whole import. Sections (at most 100) are one `INSERT ... SELECT FROM unnest($names) WITH ORDINALITY`.

Measured on Docker Desktop for Windows: about 1.5 s for 20,000 seats, of which validation is about 20 ms and the two per-row foreign-key checks about 1.37 s (`EXPLAIN ANALYZE`). See the module guide's known limits for the redundant foreign key.

### Caching the layout

1. **No caching**: every seat-map visitor costs three queries and ~376 KB of JSON encoding.
2. **ETag from a hash of the body**: correct for changing data, but the body must be built (or the hash stored) to answer.
3. **Immutable responses keyed by venue ID**: a layout never changes, and a changed layout would be a new venue with a new ID and URL. `Cache-Control: public, max-age=31536000, immutable` and a strong `ETag: "layout-v1-<venue id>"`.

**Chosen: 3.** The `v1` in the ETag is bumped if the response format ever changes, so caches holding the old format stop matching.

## Consequences

- Seeded venues pass exactly the checks API imports pass; future internal callers do too.
- Changing a limit means changing the schema and `validate.go` together; the test fails otherwise.
- Nothing may ever update `venue_seats` or the layout-relevant columns of `venues` and `venue_sections`; doing so would serve stale layouts from caches for up to a year. Renaming a venue (spec 6.2 allows name and address) does not affect the layout response, which contains neither.
- Revisit the caching if layouts ever become editable (use a version column in the ETag and URL), and the import speed if imports become frequent (drop the redundant foreign key).

## References

Spec 6.2, 16.2; `backend/internal/venues/validate.go`, `service.go`, `handler.go`; `backend/db/queries/venues.sql`; [modules/venues.md](../modules/venues.md); [steps/07-venues.md](../steps/07-venues.md).
