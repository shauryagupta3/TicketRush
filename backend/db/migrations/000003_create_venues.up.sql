-- Venue layouts (docs/spec.md section 6.2). A layout is immutable after
-- import: to change one, import a new venue. Venues are a shared catalogue:
-- any organizer may create events on any venue.

CREATE TABLE venues (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    name       text        NOT NULL,
    city       text        NOT NULL,
    address    text        NOT NULL DEFAULT '',
    created_by uuid        NOT NULL,
    seat_count integer     NOT NULL,
    -- Bounding box of the seat coordinates, for drawing the map.
    width      integer     NOT NULL,
    height     integer     NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT venues_created_by_fkey FOREIGN KEY (created_by) REFERENCES users (id),
    CONSTRAINT venues_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT venues_city_check CHECK (length(btrim(city)) BETWEEN 1 AND 100),
    CONSTRAINT venues_address_check CHECK (length(address) <= 500),
    CONSTRAINT venues_seat_count_check CHECK (seat_count > 0),
    CONSTRAINT venues_size_check CHECK (width > 0 AND height > 0)
);

CREATE INDEX venues_created_by_idx ON venues (created_by);
-- Event search filters by city (case-insensitive) through the venue.
CREATE INDEX venues_city_lower_idx ON venues (lower(city));

CREATE TABLE venue_sections (
    id         uuid    PRIMARY KEY DEFAULT uuidv7(),
    venue_id   uuid    NOT NULL,
    name       text    NOT NULL,
    sort_order integer NOT NULL,

    CONSTRAINT venue_sections_venue_id_fkey FOREIGN KEY (venue_id) REFERENCES venues (id) ON DELETE CASCADE,
    CONSTRAINT venue_sections_venue_id_name_key UNIQUE (venue_id, name),
    CONSTRAINT venue_sections_venue_id_sort_order_key UNIQUE (venue_id, sort_order),
    -- Lets event_section_tiers check that a section belongs to the event's venue.
    CONSTRAINT venue_sections_venue_id_id_key UNIQUE (venue_id, id),
    CONSTRAINT venue_sections_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 50),
    CONSTRAINT venue_sections_sort_order_check CHECK (sort_order >= 0)
);

CREATE TABLE venue_seats (
    id          uuid    PRIMARY KEY DEFAULT uuidv7(),
    venue_id    uuid    NOT NULL,
    section_id  uuid    NOT NULL,
    -- 0-based position in the venue; the API and the realtime protocol
    -- address seats by this number (docs/spec.md 6.2).
    seat_idx    integer NOT NULL,
    row_label   text    NOT NULL,
    seat_number integer NOT NULL,
    x           integer NOT NULL,
    y           integer NOT NULL,

    CONSTRAINT venue_seats_venue_id_fkey FOREIGN KEY (venue_id) REFERENCES venues (id) ON DELETE CASCADE,
    -- The section must belong to the same venue.
    CONSTRAINT venue_seats_section_fkey FOREIGN KEY (venue_id, section_id) REFERENCES venue_sections (venue_id, id) ON DELETE CASCADE,
    CONSTRAINT venue_seats_venue_id_seat_idx_key UNIQUE (venue_id, seat_idx),
    CONSTRAINT venue_seats_section_row_number_key UNIQUE (section_id, row_label, seat_number),
    CONSTRAINT venue_seats_seat_idx_check CHECK (seat_idx >= 0),
    CONSTRAINT venue_seats_row_label_check CHECK (length(btrim(row_label)) BETWEEN 1 AND 10),
    CONSTRAINT venue_seats_seat_number_check CHECK (seat_number > 0),
    CONSTRAINT venue_seats_position_check CHECK (x >= 0 AND y >= 0)
);

CREATE INDEX venue_seats_section_id_idx ON venue_seats (section_id);
