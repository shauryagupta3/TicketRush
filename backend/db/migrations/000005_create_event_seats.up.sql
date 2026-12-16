-- The seats of each published event (docs/spec.md section 6.3): the hot
-- table of the whole system. Created by publishing (events module, one
-- INSERT ... SELECT); every later status change belongs to the inventory
-- module and is a conditional UPDATE (ADR-0003).
--
-- hold_id will reference holds(id); the holds table and that foreign key
-- arrive with the hold transaction (step 11).

CREATE TABLE event_seats (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    event_id      uuid        NOT NULL,
    venue_seat_id uuid        NOT NULL,
    seat_idx      integer     NOT NULL,
    price_tier_id uuid        NOT NULL,
    status        text        NOT NULL DEFAULT 'AVAILABLE',
    hold_id       uuid,
    held_until    timestamptz,
    version       bigint      NOT NULL DEFAULT 0,
    updated_at    timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT event_seats_event_id_fkey FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE,
    CONSTRAINT event_seats_venue_seat_id_fkey FOREIGN KEY (venue_seat_id) REFERENCES venue_seats (id),
    CONSTRAINT event_seats_price_tier_fkey FOREIGN KEY (event_id, price_tier_id) REFERENCES price_tiers (event_id, id),
    CONSTRAINT event_seats_event_id_venue_seat_id_key UNIQUE (event_id, venue_seat_id),
    CONSTRAINT event_seats_event_id_seat_idx_key UNIQUE (event_id, seat_idx),
    CONSTRAINT event_seats_status_check CHECK (status IN ('AVAILABLE', 'HELD', 'SOLD')),
    -- A seat is HELD exactly when it names its hold and when that hold ends.
    CONSTRAINT event_seats_hold_check CHECK ((status = 'HELD') = (hold_id IS NOT NULL AND held_until IS NOT NULL)),
    CONSTRAINT event_seats_version_check CHECK (version >= 0)
);

-- Counting and listing seats of one event by status (sale stats, sold out).
CREATE INDEX event_seats_event_id_status_idx ON event_seats (event_id, status);
-- Confirm and expire find a hold's seats (docs/spec.md 6.3).
CREATE INDEX event_seats_hold_id_idx ON event_seats (hold_id) WHERE hold_id IS NOT NULL;
CREATE INDEX event_seats_price_tier_id_idx ON event_seats (price_tier_id);
