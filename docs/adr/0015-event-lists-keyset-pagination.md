# 0015. Event lists: keyset pagination with an opaque cursor

- **Status:** Accepted
- **Date:** 2026-12-16
- **Step:** 08

## Context

The public event search (`GET /events`) and the organizer list (`GET /org/events`) are the first paged lists of the API. Spec 16 fixes the interface (`?cursor=&limit=`, response `next_cursor`) but not what a cursor contains. The public list is read by every visitor, including during a flash sale, and events are added and cancelled while people page through it. Whatever is chosen here becomes the pattern for later lists (orders, tickets, admin search).

## Options

1. **Offset pagination** (`OFFSET n LIMIT k`, the cursor just encodes n). Simple, but Postgres reads and throws away the first n rows on every page, and a row inserted or removed before the current position shifts everything: the reader sees a row twice or never.
2. **Keyset pagination with plain parameters** (`?after_starts_at=...&after_id=...`). Fast and stable, but the sort key becomes part of the public contract: changing the order (or adding a tie-breaker) is a breaking API change, and clients are tempted to build positions themselves.
3. **Keyset pagination with an opaque cursor**: the server encodes the sort key of the last row of a page (`starts_at, id` for the public list; `created_at, id` for the organizer list) as base64url JSON. The client only passes it back.

## Decision

Option 3.

| Piece | Choice | Why |
|---|---|---|
| Sort keys | Public: `(starts_at, id)` ascending. Organizer: `(created_at, id)` descending | A unique total order: `id` breaks ties between equal times, so a page boundary inside a group of equal times neither skips nor repeats |
| Query | Row comparison `(starts_at, id) > ($t, $id)`, `LIMIT size + 1` | Uses the `events_status_starts_at_idx (status, starts_at, id)` index; the extra row says whether a next page exists without a `count(*)` |
| Encoding | base64url (no padding) of `{"k": list, "t": time, "id": uuid}` | URL-safe, short (≈ 110 characters, the spec allows 200), times keep their microseconds |
| List kind `k` | `p` (public) or `o` (organizer) | A cursor from one list is refused by the other instead of returning nonsense |
| Bad cursor | `400 VALIDATION_FAILED`, `details.fields["query.cursor"]` | Same key the request validator uses for query parameters (`query.limit`), so clients handle one key |
| Filters | Not stored in the cursor | Keyset positions stay valid when filters change; the client sends the same filters with each page |
| Page size | Default 20, maximum 50 (spec schema) | Bounded work per request |

The cursor is not signed. It only carries a position in a list the caller may read anyway; a forged cursor can only start the list somewhere else.

## Consequences

- Each page costs one index range scan, however deep the reader pages.
- Events published or cancelled while someone pages do not shift later pages.
- The format can change later (for example adding a sort option) without an API change, because clients must treat cursors as opaque; old cursors may then be rejected with `VALIDATION_FAILED`, and clients start again from the first page.
- Optional filters are written as `(param IS NULL OR ...)` in one sqlc query. After five executions Postgres may switch to a generic plan that cannot use the filter values; at the expected data size this is fine, and step 15 (load tests) is where to check it.

## References

`backend/internal/events/cursor.go`, `backend/db/queries/events.sql` (`ListPublicEvents`, `ListOrgEvents`), `backend/db/migrations/000004_create_events.up.sql` (indexes), spec 16, [modules/events.md](../modules/events.md).
