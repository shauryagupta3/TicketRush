-- name: InsertVenue :one
-- InsertVenue stores a venue's header row. seat_count, width and height were
-- computed from the validated layout.
INSERT INTO venues (name, city, address, created_by, seat_count, width, height)
VALUES (
    sqlc.arg(name), sqlc.arg(city), sqlc.arg(address), sqlc.arg(created_by),
    sqlc.arg(seat_count), sqlc.arg(width), sqlc.arg(height)
)
RETURNING id, created_at;

-- name: InsertSections :many
-- InsertSections stores all sections of a venue in one statement. The
-- section at position i of names (0-based) gets sort_order i; the returned
-- rows carry the generated IDs keyed by sort_order. Duplicate names violate
-- venue_sections_venue_id_name_key.
INSERT INTO venue_sections (venue_id, name, sort_order)
SELECT sqlc.arg(venue_id), s.name, (s.position - 1)::integer
FROM unnest(sqlc.arg(names)::text[]) WITH ORDINALITY AS s (name, position)
RETURNING id, sort_order;

-- name: InsertSeats :copyfrom
-- InsertSeats bulk-loads a venue's seats with the COPY protocol: 20,000 rows
-- in one round trip instead of 20,000 INSERTs. A duplicate (row, number) in
-- a section violates venue_seats_section_row_number_key.
INSERT INTO venue_seats (venue_id, section_id, seat_idx, row_label, seat_number, x, y)
VALUES (
    sqlc.arg(venue_id), sqlc.arg(section_id), sqlc.arg(seat_idx), sqlc.arg(row_label),
    sqlc.arg(seat_number), sqlc.arg(x), sqlc.arg(y)
);

-- name: ListVenues :many
-- ListVenues returns every venue, newest first. Venues are a shared
-- catalogue, small enough to list without pagination for now.
SELECT id, name, city, address, seat_count, created_at
FROM venues
ORDER BY created_at DESC, id DESC;

-- name: GetVenue :one
-- GetVenue returns one venue's header row.
SELECT id, name, city, address, seat_count, width, height, created_at
FROM venues
WHERE id = sqlc.arg(id);

-- name: ListSections :many
-- ListSections returns a venue's sections in sort order with the number of
-- seats in each (venue_seats_section_id_idx makes the count an index scan).
SELECT
    s.id, s.name, s.sort_order,
    (SELECT count(*) FROM venue_seats AS seat WHERE seat.section_id = s.id)::integer AS seat_count
FROM venue_sections AS s
WHERE s.venue_id = sqlc.arg(venue_id)
ORDER BY s.sort_order;

-- name: ListSectionNames :many
-- ListSectionNames returns a venue's sections in sort order, without the
-- seat counts the layout does not need.
SELECT id, name
FROM venue_sections
WHERE venue_id = sqlc.arg(venue_id)
ORDER BY sort_order;

-- name: ListLayoutSeats :many
-- ListLayoutSeats returns every seat of a venue in seat_idx order, read in
-- order from the venue_seats_venue_id_seat_idx_key index (no sort step).
SELECT section_id, row_label, seat_number, x, y
FROM venue_seats
WHERE venue_id = sqlc.arg(venue_id)
ORDER BY seat_idx;
