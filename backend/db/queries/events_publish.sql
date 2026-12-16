-- Publishing and the event seat map (events module, docs/spec.md 8.10).
-- Generated into internal/events/publishdb, separate from the events
-- module's other queries (events.sql) so the two could be built in
-- parallel. The events module reads the venue tables here (it never
-- writes them): publishing copies the venue's seats.

-- name: LockEventForPublish :one
-- LockEventForPublish reads the event to publish and locks its row, so a
-- second publish (or a tiers change that also locks the event) waits for
-- this one to finish and then sees the new status. Reports, by the database
-- clock, whether the event still starts in the future.
-- Locks: one events row (lock order position 3, docs/spec.md 7.2). Publish
-- locks nothing before it.
SELECT
    id, venue_id, organizer_id, status,
    (starts_at > now())::boolean AS starts_in_future
FROM events
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: ListUnmappedSections :many
-- ListUnmappedSections returns the sections of the venue that the event has
-- no tier for, in the venue's order. Publishing needs none.
SELECT vs.id
FROM venue_sections AS vs
WHERE vs.venue_id = sqlc.arg(venue_id)
  AND NOT EXISTS (
      SELECT 1 FROM event_section_tiers AS est
      WHERE est.event_id = sqlc.arg(event_id) AND est.section_id = vs.id
  )
ORDER BY vs.sort_order;

-- name: CountEventTiers :one
-- CountEventTiers counts the event's price tiers.
SELECT count(*)::integer AS tier_count FROM price_tiers WHERE event_id = sqlc.arg(event_id);

-- name: GetVenueSeatCount :one
-- GetVenueSeatCount returns how many seats the venue declares; publishing
-- must create exactly that many.
SELECT seat_count FROM venues WHERE id = sqlc.arg(id);

-- name: SetPublishStatementTimeout :exec
-- SetPublishStatementTimeout raises statement_timeout for the rest of the
-- current transaction only (set_config with is_local = true). Creating
-- 20,000 seats runs 60,000 foreign-key checks and can take seconds, close
-- to the api pool's 5 s limit (ADR-0016). lock_timeout is unchanged, so a
-- blocked publish still fails fast.
SELECT set_config('statement_timeout', sqlc.arg(timeout)::text, true);

-- name: InsertEventSeats :execrows
-- InsertEventSeats creates every seat of the event in one statement
-- (docs/spec.md 8.10): one row per venue seat, at the tier of its section,
-- AVAILABLE, version 0. Runs entirely inside Postgres, so 20,000 seats take
-- a fraction of a second. A section without a tier produces no rows, which
-- the caller detects by comparing the count with the venue's seat count.
-- Locks: only the new rows (invisible to others until commit).
INSERT INTO event_seats (event_id, venue_seat_id, seat_idx, price_tier_id, status, updated_at)
SELECT sqlc.arg(event_id), vs.id, vs.seat_idx, est.price_tier_id, 'AVAILABLE', now()
FROM venue_seats AS vs
JOIN event_section_tiers AS est
  ON est.section_id = vs.section_id AND est.event_id = sqlc.arg(event_id)
WHERE vs.venue_id = sqlc.arg(venue_id);

-- name: MarkEventPublished :execrows
-- MarkEventPublished moves a draft to PUBLISHED with its seat count. The
-- status and start-time conditions repeat what the caller checked under the
-- row lock: zero rows means the event was not a publishable draft (ADR-0003).
UPDATE events SET
    status       = 'PUBLISHED',
    seat_total   = sqlc.arg(seat_total)::integer,
    published_at = now(),
    updated_at   = now()
WHERE id = sqlc.arg(id)
  AND status = 'DRAFT'
  AND starts_at > now();

-- name: GetSeatMapEvent :one
-- GetSeatMapEvent reads what the seat map needs to know about the event
-- before reading its seats: the status (only published or cancelled events
-- have a public seat map) and the publication time, which identifies the
-- immutable seat map (its ETag).
SELECT id, venue_id, status, published_at
FROM events
WHERE id = sqlc.arg(id);

-- name: ListEventTiers :many
-- ListEventTiers returns the event's price tiers in display order.
SELECT id, name, price_paise, color, sort_order
FROM price_tiers
WHERE event_id = sqlc.arg(event_id)
ORDER BY sort_order;

-- name: ListSeatTierIDs :many
-- ListSeatTierIDs returns the tier of every seat of the event in seat_idx
-- order (element i is the seat with seat_idx i), using the unique index
-- event_seats_event_id_seat_idx_key.
SELECT price_tier_id
FROM event_seats
WHERE event_id = sqlc.arg(event_id)
ORDER BY seat_idx;

-- Interim event details (publish_detail.go). Step 08 owns the real
-- EventDetail mapping; these two queries and publish_detail.go are deleted
-- when the steps are integrated.

-- name: GetInterimEventDetail :one
-- GetInterimEventDetail reads an event with its venue and derives the sale
-- state by the database clock (docs/spec.md 5.5; SOLD_OUT is not derived
-- here). Interim: replaced by the events handler at integration.
SELECT
    e.id, e.organizer_id, e.title, e.description, e.category, e.starts_at,
    e.sale_opens_at, e.status, e.high_demand, e.admission_rate, e.admission_cap,
    e.seat_total, e.published_at, e.cancelled_at, e.created_at,
    v.id AS venue_id, v.name AS venue_name, v.city AS venue_city,
    (CASE
        WHEN e.status = 'CANCELLED' THEN 'CANCELLED'
        WHEN e.status = 'DRAFT' THEN 'DRAFT'
        WHEN now() >= e.starts_at THEN 'SALE_CLOSED'
        WHEN now() >= e.sale_opens_at THEN 'ON_SALE'
        WHEN e.high_demand AND now() >= e.sale_opens_at - interval '15 minutes' THEN 'LOBBY'
        ELSE 'UPCOMING'
    END)::text AS sale_state,
    now()::timestamptz AS server_time
FROM events AS e
JOIN venues AS v ON v.id = e.venue_id
WHERE e.id = sqlc.arg(id);

-- name: ListInterimSectionTiers :many
-- ListInterimSectionTiers returns the event's section-to-tier mapping in the
-- venue's section order. Interim: replaced by the events handler at
-- integration.
SELECT est.section_id, vs.name AS section_name, est.price_tier_id
FROM event_section_tiers AS est
JOIN venue_sections AS vs ON vs.id = est.section_id
WHERE est.event_id = sqlc.arg(event_id)
ORDER BY vs.sort_order;
