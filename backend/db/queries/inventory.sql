-- Inventory module (docs/spec.md 5.1, 6.3, 13.2): the read side of
-- event_seats so far. Holds and every status change arrive in step 11.

-- name: GetSeatSnapshot :one
-- GetSeatSnapshot reads, in one statement and so from one moment, the
-- event's status (only published or cancelled events have public seats),
-- the database clock (the snapshot's as_of) and every seat in seat_idx
-- order: codes has one letter per seat (A available, H held, S sold;
-- docs/spec.md 13.2) and versions one number per seat. Element i is the
-- seat with seat_idx i (seat indexes run 0..n-1 without gaps by
-- construction of the venue import).
--
-- The string and the array are built inside Postgres and arrive as one
-- row: for 20,000 seats that is several times faster and about 40,000
-- allocations cheaper than one row per seat (docs/steps/09-publish-seatmap.md).
SELECT
    e.status,
    now()::timestamptz AS as_of,
    seats.codes::text AS codes,
    seats.versions::bigint[] AS versions
FROM events AS e
CROSS JOIN LATERAL (
    SELECT
        COALESCE(string_agg(
            CASE s.status WHEN 'AVAILABLE' THEN 'A' WHEN 'HELD' THEN 'H' ELSE 'S' END,
            '' ORDER BY s.seat_idx), '') AS codes,
        COALESCE(array_agg(s.version ORDER BY s.seat_idx), '{}') AS versions
    FROM event_seats AS s
    WHERE s.event_id = e.id
) AS seats
WHERE e.id = sqlc.arg(id);

-- name: ListSoldOut :many
-- ListSoldOut reports for each requested event whether it is sold out: it
-- has seats and none is AVAILABLE or HELD (docs/spec.md 5.5). Both checks
-- stop at the first matching row of event_seats_event_id_status_idx, so the
-- cost does not grow with the number of seats. Unknown events and events
-- without seats are not sold out.
SELECT
    e.id::uuid AS event_id,
    (EXISTS (SELECT 1 FROM event_seats AS s WHERE s.event_id = e.id)
        AND NOT EXISTS (
            SELECT 1 FROM event_seats AS s
            WHERE s.event_id = e.id AND s.status IN ('AVAILABLE', 'HELD')
        ))::boolean AS sold_out
FROM unnest(sqlc.arg(event_ids)::uuid[]) AS e (id);
