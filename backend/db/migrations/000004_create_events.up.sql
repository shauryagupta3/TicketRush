-- Events, price tiers and the tier of each venue section
-- (docs/spec.md sections 5.5 and 6.3).

CREATE TABLE events (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    venue_id       uuid        NOT NULL,
    organizer_id   uuid        NOT NULL,
    title          text        NOT NULL,
    description    text        NOT NULL DEFAULT '',
    category       text        NOT NULL,
    starts_at      timestamptz NOT NULL,
    sale_opens_at  timestamptz NOT NULL,
    status         text        NOT NULL DEFAULT 'DRAFT',
    high_demand    boolean     NOT NULL DEFAULT false,
    admission_rate integer     NOT NULL DEFAULT 20,
    admission_cap  integer     NOT NULL DEFAULT 1000,
    -- Number of seats, set when the event is published.
    seat_total     integer,
    published_at   timestamptz,
    cancelled_at   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT events_venue_id_fkey FOREIGN KEY (venue_id) REFERENCES venues (id),
    CONSTRAINT events_organizer_id_fkey FOREIGN KEY (organizer_id) REFERENCES users (id),
    CONSTRAINT events_title_check CHECK (length(btrim(title)) BETWEEN 1 AND 200),
    CONSTRAINT events_description_check CHECK (length(description) <= 5000),
    CONSTRAINT events_category_check CHECK (category IN ('music', 'sports', 'comedy', 'theatre', 'conference', 'other')),
    CONSTRAINT events_status_check CHECK (status IN ('DRAFT', 'PUBLISHED', 'CANCELLED')),
    CONSTRAINT events_sale_before_start_check CHECK (sale_opens_at < starts_at),
    CONSTRAINT events_admission_rate_check CHECK (admission_rate BETWEEN 1 AND 1000),
    CONSTRAINT events_admission_cap_check CHECK (admission_cap BETWEEN 1 AND 100000),
    -- A draft has never been published; anything else has, with its seats counted.
    CONSTRAINT events_published_check CHECK (
        (status = 'DRAFT') = (published_at IS NULL)
        AND (status = 'DRAFT') = (seat_total IS NULL)
    ),
    CONSTRAINT events_cancelled_check CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    CONSTRAINT events_seat_total_check CHECK (seat_total IS NULL OR seat_total > 0)
);

-- Public listing: published events by start time (keyset pagination on starts_at, id).
CREATE INDEX events_status_starts_at_idx ON events (status, starts_at, id);
CREATE INDEX events_venue_id_idx ON events (venue_id);
CREATE INDEX events_organizer_id_idx ON events (organizer_id, created_at DESC);

CREATE TABLE price_tiers (
    id          uuid    PRIMARY KEY DEFAULT uuidv7(),
    event_id    uuid    NOT NULL,
    name        text    NOT NULL,
    price_paise bigint  NOT NULL,
    color       text    NOT NULL,
    sort_order  integer NOT NULL,

    CONSTRAINT price_tiers_event_id_fkey FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE,
    CONSTRAINT price_tiers_event_id_name_key UNIQUE (event_id, name),
    CONSTRAINT price_tiers_event_id_sort_order_key UNIQUE (event_id, sort_order),
    -- Lets event_section_tiers require that a tier belongs to the same event.
    CONSTRAINT price_tiers_event_id_id_key UNIQUE (event_id, id),
    CONSTRAINT price_tiers_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 50),
    CONSTRAINT price_tiers_price_paise_check CHECK (price_paise > 0),
    CONSTRAINT price_tiers_color_check CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
    CONSTRAINT price_tiers_sort_order_check CHECK (sort_order >= 0)
);

-- Which tier each section of the event's venue is sold at. Publishing needs
-- a row for every section.
CREATE TABLE event_section_tiers (
    event_id      uuid NOT NULL,
    section_id    uuid NOT NULL,
    price_tier_id uuid NOT NULL,

    CONSTRAINT event_section_tiers_pkey PRIMARY KEY (event_id, section_id),
    CONSTRAINT event_section_tiers_event_id_fkey FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE,
    CONSTRAINT event_section_tiers_section_id_fkey FOREIGN KEY (section_id) REFERENCES venue_sections (id),
    -- The tier must belong to the same event.
    CONSTRAINT event_section_tiers_tier_fkey FOREIGN KEY (event_id, price_tier_id) REFERENCES price_tiers (event_id, id) ON DELETE CASCADE
);

CREATE INDEX event_section_tiers_price_tier_id_idx ON event_section_tiers (price_tier_id);
