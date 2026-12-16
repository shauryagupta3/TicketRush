-- Queries of the events module (docs/spec.md sections 5.5 and 6.3).
--
-- The events module writes only events, price_tiers and event_section_tiers.
-- It also READS venues and venue_sections (venue name and city for listings,
-- section names, which sections belong to a venue): a documented read-only
-- exception to the module boundary, see docs/modules/events.md. It never
-- writes them.
--
-- Times are compared with the database clock (now(), spec 7.4). Queries that
-- feed the derived sale state return that clock as db_now, so the sale state
-- and server_time come from the same instant.

-- name: DatabaseNow :one
-- DatabaseNow returns the database clock (the transaction's start time inside
-- a transaction).
SELECT now()::timestamptz AS db_now;

-- name: CreateEvent :one
-- CreateEvent inserts a draft. An unknown venue violates events_venue_id_fkey.
INSERT INTO events (
    venue_id, organizer_id, title, description, category,
    starts_at, sale_opens_at, high_demand, admission_rate, admission_cap
)
VALUES (
    sqlc.arg(venue_id), sqlc.arg(organizer_id), sqlc.arg(title), sqlc.arg(description), sqlc.arg(category),
    sqlc.arg(starts_at), sqlc.arg(sale_opens_at), sqlc.arg(high_demand), sqlc.arg(admission_rate), sqlc.arg(admission_cap)
)
RETURNING id;

-- name: GetEvent :one
-- GetEvent reads one event with its venue's name and city (read-only join on
-- venues), the cheapest tier and the database clock.
SELECT
    e.id, e.venue_id, e.organizer_id, e.title, e.description, e.category,
    e.starts_at, e.sale_opens_at, e.status, e.high_demand,
    e.admission_rate, e.admission_cap, e.seat_total,
    e.published_at, e.cancelled_at, e.created_at,
    v.name AS venue_name,
    v.city AS venue_city,
    now()::timestamptz AS db_now
FROM events e
JOIN venues v ON v.id = e.venue_id
WHERE e.id = sqlc.arg(id);

-- name: ListEventTiers :many
-- ListEventTiers returns an event's tiers in sort order, each joined with the
-- sections sold at it (one row per tier and section; a tier without sections
-- gives one row with NULL section columns). One statement, so tiers and
-- mapping always come from the same snapshot, even while setEventTiers
-- replaces them.
SELECT
    t.id, t.name, t.price_paise, t.color, t.sort_order,
    est.section_id,
    vs.name AS section_name,
    vs.sort_order AS section_sort_order
FROM price_tiers t
LEFT JOIN event_section_tiers est ON est.event_id = t.event_id AND est.price_tier_id = t.id
LEFT JOIN venue_sections vs ON vs.id = est.section_id
WHERE t.event_id = sqlc.arg(event_id)
ORDER BY t.sort_order, vs.sort_order;

-- name: LockEvent :one
-- LockEvent reads an event for a change and locks its row, so concurrent
-- edits of the same event (updateEvent, setEventTiers, and publish and cancel
-- later) run one after another and each sees the previous one's result.
-- Locks: one events row (position 3 in the global lock order, spec 7.2).
SELECT
    id, venue_id, organizer_id, title, description, category,
    starts_at, sale_opens_at, status, high_demand, admission_rate, admission_cap,
    now()::timestamptz AS db_now
FROM events
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: UpdateDraftEvent :execrows
-- UpdateDraftEvent writes every editable field of a draft. The caller holds
-- the row lock (LockEvent) and has merged the request into the current row.
UPDATE events SET
    title          = sqlc.arg(title),
    description    = sqlc.arg(description),
    category       = sqlc.arg(category),
    starts_at      = sqlc.arg(starts_at),
    sale_opens_at  = sqlc.arg(sale_opens_at),
    high_demand    = sqlc.arg(high_demand),
    admission_rate = sqlc.arg(admission_rate),
    admission_cap  = sqlc.arg(admission_cap),
    updated_at     = now()
WHERE id = sqlc.arg(id) AND status = 'DRAFT';

-- name: UpdateEventAdmission :execrows
-- UpdateEventAdmission changes the waiting room's admission rate and cap of a
-- published event, the only fields editable after publishing (spec 5.5).
UPDATE events SET
    admission_rate = sqlc.arg(admission_rate),
    admission_cap  = sqlc.arg(admission_cap),
    updated_at     = now()
WHERE id = sqlc.arg(id) AND status = 'PUBLISHED';

-- name: ListVenueSectionIDs :many
-- ListVenueSectionIDs returns which of the given section IDs belong to the
-- venue (read-only use of venue_sections).
SELECT id
FROM venue_sections
WHERE venue_id = sqlc.arg(venue_id) AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteSectionTiers :exec
-- DeleteSectionTiers removes an event's whole section-to-tier mapping.
DELETE FROM event_section_tiers
WHERE event_id = sqlc.arg(event_id);

-- name: DeletePriceTiers :exec
-- DeletePriceTiers removes all of an event's tiers.
DELETE FROM price_tiers
WHERE event_id = sqlc.arg(event_id);

-- name: InsertPriceTiers :many
-- InsertPriceTiers inserts all tiers of an event in one statement (the arrays
-- are parallel: element i of each describes tier i; several unnest calls in
-- one SELECT list advance together).
INSERT INTO price_tiers (event_id, name, price_paise, color, sort_order)
SELECT
    sqlc.arg(event_id)::uuid,
    unnest(sqlc.arg(names)::text[]),
    unnest(sqlc.arg(prices_paise)::bigint[]),
    unnest(sqlc.arg(colors)::text[]),
    unnest(sqlc.arg(sort_orders)::integer[])
RETURNING id, name;

-- name: InsertSectionTiers :exec
-- InsertSectionTiers maps sections to tiers in one statement (parallel
-- arrays). The tier must belong to the same event (event_section_tiers_tier_fkey).
INSERT INTO event_section_tiers (event_id, section_id, price_tier_id)
SELECT
    sqlc.arg(event_id)::uuid,
    unnest(sqlc.arg(section_ids)::uuid[]),
    unnest(sqlc.arg(price_tier_ids)::uuid[]);

-- name: ListPublicEvents :many
-- ListPublicEvents is the public search: published and cancelled events that
-- have not started, soonest first, with keyset pagination on (starts_at, id)
-- after the cursor position. Every filter is optional (NULL = no filter).
-- title_pattern is an ILIKE pattern whose %, _ and \ the caller has escaped.
-- Fetch one row more than the page size to learn whether a next page exists.
SELECT
    e.id, e.title, e.category, e.starts_at, e.sale_opens_at, e.status, e.high_demand,
    v.id AS venue_id,
    v.name AS venue_name,
    v.city AS venue_city,
    -- The cheapest tier, 0 when the event has no tiers yet (prices are > 0 by
    -- price_tiers_price_paise_check, so 0 cannot be a real price).
    COALESCE((SELECT min(pt.price_paise) FROM price_tiers pt WHERE pt.event_id = e.id), 0)::bigint AS price_from_paise,
    now()::timestamptz AS db_now
FROM events e
JOIN venues v ON v.id = e.venue_id
WHERE e.status IN ('PUBLISHED', 'CANCELLED')
  AND e.starts_at > now()
  AND (sqlc.narg(city)::text IS NULL OR lower(v.city) = lower(sqlc.narg(city)::text))
  AND (sqlc.narg(category)::text IS NULL OR e.category = sqlc.narg(category)::text)
  AND (sqlc.narg(starts_from)::timestamptz IS NULL OR e.starts_at >= sqlc.narg(starts_from)::timestamptz)
  AND (sqlc.narg(starts_before)::timestamptz IS NULL OR e.starts_at < sqlc.narg(starts_before)::timestamptz)
  AND (sqlc.narg(title_pattern)::text IS NULL OR e.title ILIKE sqlc.narg(title_pattern)::text ESCAPE '\')
  AND (sqlc.narg(after_starts_at)::timestamptz IS NULL
       OR (e.starts_at, e.id) > (sqlc.narg(after_starts_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(page_limit);

-- name: ListOrgEvents :many
-- ListOrgEvents lists events newest first (created_at, id descending), drafts
-- included, with keyset pagination before the cursor position. organizer_id
-- NULL lists every organizer's events (admins).
SELECT
    e.id, e.title, e.category, e.starts_at, e.sale_opens_at, e.status, e.high_demand, e.created_at,
    v.id AS venue_id,
    v.name AS venue_name,
    v.city AS venue_city,
    -- The cheapest tier, 0 when the event has no tiers yet (prices are > 0 by
    -- price_tiers_price_paise_check, so 0 cannot be a real price).
    COALESCE((SELECT min(pt.price_paise) FROM price_tiers pt WHERE pt.event_id = e.id), 0)::bigint AS price_from_paise,
    now()::timestamptz AS db_now
FROM events e
JOIN venues v ON v.id = e.venue_id
WHERE (sqlc.narg(organizer_id)::uuid IS NULL OR e.organizer_id = sqlc.narg(organizer_id)::uuid)
  AND (sqlc.narg(before_created_at)::timestamptz IS NULL
       OR (e.created_at, e.id) < (sqlc.narg(before_created_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY e.created_at DESC, e.id DESC
LIMIT sqlc.arg(page_limit);
