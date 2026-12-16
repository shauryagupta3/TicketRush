// Package seatfixture builds venues, events, tiers and seats directly in a
// test database with SQL, for tests of publishing, seat maps and seat
// status. Large venues are generated inside Postgres (generate_series), so
// a 20,000-seat venue takes milliseconds.
//
// Only _test.go files import it. It writes other modules' tables on
// purpose: tests arrange data that has no API in this branch yet (venue
// import and event drafts are steps 07 and 08).
package seatfixture

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB is what the fixtures need: *pgxpool.Pool and *pgx.Conn both qualify.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// User inserts a user with role (customer, organizer, admin) who cannot log
// in (the password hash is not a real one) and returns its id.
func User(t testing.TB, db DB, email, role string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, db.QueryRow(context.Background(),
		`INSERT INTO users (email, password_hash, role) VALUES ($1, 'not-a-hash', $2) RETURNING id`,
		email, role).Scan(&id))
	return id
}

// UserID returns the id of the user with email.
func UserID(t testing.TB, db DB, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, db.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, email).Scan(&id))
	return id
}

// Venue is a generated venue.
type Venue struct {
	ID uuid.UUID
	// Sections in sort order.
	Sections []uuid.UUID
	// SeatsPerSection seats belong to each section; section i holds
	// seat_idx i*SeatsPerSection to (i+1)*SeatsPerSection-1.
	SeatsPerSection int
}

// SeatCount is the number of seats in the venue.
func (v Venue) SeatCount() int { return len(v.Sections) * v.SeatsPerSection }

// NewVenue creates a venue with sections sections of seatsPerSection seats
// each (rows of 50), created by createdBy.
func NewVenue(t testing.TB, db DB, createdBy uuid.UUID, sections, seatsPerSection int) Venue {
	t.Helper()
	ctx := context.Background()
	v := Venue{SeatsPerSection: seatsPerSection}
	must(t, db.QueryRow(ctx, `
		INSERT INTO venues (name, city, created_by, seat_count, width, height)
		VALUES ('Fixture Arena ' || gen_random_uuid(), 'Pune', $1, $2, 2000, 2000)
		RETURNING id`, createdBy, sections*seatsPerSection).Scan(&v.ID))
	if sections == 0 {
		return v
	}
	rows, err := db.Query(ctx, `
		INSERT INTO venue_sections (venue_id, name, sort_order)
		SELECT $1, 'Section ' || s, s FROM generate_series(0, $2 - 1) AS s
		RETURNING id, sort_order`, v.ID, sections)
	must(t, err)
	type section struct {
		id    uuid.UUID
		order int
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (section, error) {
		var s section
		return s, r.Scan(&s.id, &s.order)
	})
	must(t, err)
	v.Sections = make([]uuid.UUID, sections)
	for _, s := range got {
		v.Sections[s.order] = s.id
	}
	_, err = db.Exec(ctx, `
		INSERT INTO venue_seats (venue_id, section_id, seat_idx, row_label, seat_number, x, y)
		SELECT $1, vs.id, vs.sort_order * $2 + n, 'R' || (n / 50 + 1), n % 50 + 1,
		       (n % 50) * 10, vs.sort_order * 100 + (n / 50) * 10
		FROM venue_sections AS vs, generate_series(0, $2 - 1) AS n
		WHERE vs.venue_id = $1`, v.ID, seatsPerSection)
	must(t, err)
	return v
}

// NewEvent creates a draft on venueID owned by organizerID that starts
// startsIn from now by the database clock (negative: already started);
// its sale opens an hour before it starts.
func NewEvent(t testing.TB, db DB, venueID, organizerID uuid.UUID, startsIn time.Duration) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, db.QueryRow(context.Background(), `
		INSERT INTO events (venue_id, organizer_id, title, category, starts_at, sale_opens_at)
		VALUES ($1, $2, 'Fixture Night', 'music',
		        now() + make_interval(secs => $3), now() + make_interval(secs => $3) - interval '1 hour')
		RETURNING id`, venueID, organizerID, startsIn.Seconds()).Scan(&id))
	return id
}

// Tier is a price tier to create.
type Tier struct {
	Name       string
	PricePaise int64
	SortOrder  int
}

// NewTiers creates the event's tiers and returns their ids in the order given.
func NewTiers(t testing.TB, db DB, eventID uuid.UUID, tiers ...Tier) []uuid.UUID {
	t.Helper()
	ids := make([]uuid.UUID, len(tiers))
	for i, tier := range tiers {
		must(t, db.QueryRow(context.Background(), `
			INSERT INTO price_tiers (event_id, name, price_paise, color, sort_order)
			VALUES ($1, $2, $3, '#d4a017', $4) RETURNING id`,
			eventID, tier.Name, tier.PricePaise, tier.SortOrder).Scan(&ids[i]))
	}
	return ids
}

// MapSection sells section sectionID of the event at tier tierID.
func MapSection(t testing.TB, db DB, eventID, sectionID, tierID uuid.UUID) {
	t.Helper()
	_, err := db.Exec(context.Background(),
		`INSERT INTO event_section_tiers (event_id, section_id, price_tier_id) VALUES ($1, $2, $3)`,
		eventID, sectionID, tierID)
	must(t, err)
}

// PublishedEvent creates a venue, a draft with one tier per section
// (section i at tier i) and publishes it with SQL, the way the publish
// service does. For tests of modules that only read published events.
func PublishedEvent(t testing.TB, db DB, organizerID uuid.UUID, sections, seatsPerSection int) (eventID uuid.UUID, venue Venue) {
	t.Helper()
	venue = NewVenue(t, db, organizerID, sections, seatsPerSection)
	eventID = NewEvent(t, db, venue.ID, organizerID, 30*24*time.Hour)
	for i, section := range venue.Sections {
		tier := NewTiers(t, db, eventID, Tier{Name: "Tier " + string(rune('A'+i)), PricePaise: int64(1000 * (i + 1)), SortOrder: i})
		MapSection(t, db, eventID, section, tier[0])
	}
	ctx := context.Background()
	_, err := db.Exec(ctx, `
		INSERT INTO event_seats (event_id, venue_seat_id, seat_idx, price_tier_id)
		SELECT $1, vs.id, vs.seat_idx, est.price_tier_id
		FROM venue_seats AS vs
		JOIN event_section_tiers AS est ON est.section_id = vs.section_id AND est.event_id = $1
		WHERE vs.venue_id = $2`, eventID, venue.ID)
	must(t, err)
	_, err = db.Exec(ctx, `
		UPDATE events SET status = 'PUBLISHED', seat_total = $2, published_at = now(), updated_at = now()
		WHERE id = $1`, eventID, venue.SeatCount())
	must(t, err)
	return eventID, venue
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("seatfixture: %v", err)
	}
}
