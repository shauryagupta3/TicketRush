package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
	"github.com/shauryagupta3/TicketRush/backend/internal/seatfixture"
)

// publishWorld is a venue with three sections of 10 seats, a draft on it
// owned by organizer, two tiers and every section mapped (sections 0 and 2
// at Gold, section 1 at Silver), ready to publish.
type publishWorld struct {
	svc       *PublishService
	db        *db.DB
	organizer uuid.UUID
	venue     seatfixture.Venue
	eventID   uuid.UUID
	gold      uuid.UUID
	silver    uuid.UUID
}

func newPublishWorld(t *testing.T) publishWorld {
	t.Helper()
	d := dbtest.Open(t)
	w := publishWorld{svc: NewPublishService(d, logging.Discard()), db: d}
	w.organizer = seatfixture.User(t, d.Pool, "org@example.com", "organizer")
	w.venue = seatfixture.NewVenue(t, d.Pool, w.organizer, 3, 10)
	w.eventID = seatfixture.NewEvent(t, d.Pool, w.venue.ID, w.organizer, 30*24*time.Hour)
	// Created in reverse display order, so "sort order" and "insertion
	// order" differ and a test relying on the wrong one fails.
	tiers := seatfixture.NewTiers(t, d.Pool, w.eventID,
		seatfixture.Tier{Name: "Silver", PricePaise: 100000, SortOrder: 1},
		seatfixture.Tier{Name: "Gold", PricePaise: 250000, SortOrder: 0})
	w.silver, w.gold = tiers[0], tiers[1]
	seatfixture.MapSection(t, d.Pool, w.eventID, w.venue.Sections[0], w.gold)
	seatfixture.MapSection(t, d.Pool, w.eventID, w.venue.Sections[1], w.silver)
	seatfixture.MapSection(t, d.Pool, w.eventID, w.venue.Sections[2], w.gold)
	return w
}

func publishAs(id uuid.UUID, role identity.Role) context.Context {
	return identity.With(context.Background(), identity.Principal{UserID: id, Role: role})
}

func publishQueryInt(t *testing.T, d *db.DB, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, d.Pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

func publishExec(t *testing.T, d *db.DB, sql string, args ...any) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func publishEventStatus(t *testing.T, d *db.DB, id uuid.UUID) string {
	t.Helper()
	var s string
	require.NoError(t, d.Pool.QueryRow(context.Background(), "SELECT status FROM events WHERE id = $1", id).Scan(&s))
	return s
}

// ---------- publish ----------

func TestPublish_CreatesEveryVenueSeatAvailableAtItsSectionsTier(t *testing.T) {
	w := newPublishWorld(t)

	res, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
	require.NoError(t, err)
	assert.Equal(t, 30, res.Seats)

	ctx := context.Background()
	var (
		status                   string
		seatTotal                int
		published, updatedRecent bool
		publishedAtEqualsUpdated bool
	)
	require.NoError(t, w.db.Pool.QueryRow(ctx, `
		SELECT status, seat_total, published_at IS NOT NULL, updated_at > now() - interval '1 minute',
		       published_at = updated_at
		FROM events WHERE id = $1`, w.eventID).Scan(&status, &seatTotal, &published, &updatedRecent, &publishedAtEqualsUpdated))
	assert.Equal(t, "PUBLISHED", status)
	assert.Equal(t, 30, seatTotal)
	assert.True(t, published)
	assert.True(t, updatedRecent)
	assert.True(t, publishedAtEqualsUpdated, "both set by the same statement")

	// Each seat copies its venue seat's index and gets its section's tier.
	rows, err := w.db.Pool.Query(ctx, `
		SELECT es.seat_idx, es.price_tier_id, es.status, es.version, es.hold_id IS NULL, es.held_until IS NULL,
		       vs.seat_idx = es.seat_idx, vs.section_id
		FROM event_seats AS es JOIN venue_seats AS vs ON vs.id = es.venue_seat_id
		WHERE es.event_id = $1 ORDER BY es.seat_idx`, w.eventID)
	require.NoError(t, err)
	defer rows.Close()
	tierOfSection := map[uuid.UUID]uuid.UUID{
		w.venue.Sections[0]: w.gold, w.venue.Sections[1]: w.silver, w.venue.Sections[2]: w.gold,
	}
	n := 0
	for rows.Next() {
		var (
			idx                      int
			tier, section            uuid.UUID
			st                       string
			version                  int64
			noHold, noUntil, sameIdx bool
		)
		require.NoError(t, rows.Scan(&idx, &tier, &st, &version, &noHold, &noUntil, &sameIdx, &section))
		assert.Equal(t, n, idx, "seat indexes are 0..n-1 without gaps")
		assert.Equal(t, tierOfSection[section], tier, "seat %d", idx)
		assert.Equal(t, "AVAILABLE", st)
		assert.Zero(t, version)
		assert.True(t, noHold && noUntil && sameIdx)
		n++
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, 30, n)
}

func TestPublish_RejectsUnmappedSectionsListingThem(t *testing.T) {
	w := newPublishWorld(t)
	publishExec(t, w.db, "DELETE FROM event_section_tiers WHERE event_id = $1 AND section_id = ANY($2)",
		w.eventID, []uuid.UUID{w.venue.Sections[0], w.venue.Sections[2]})

	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)

	require.ErrorIs(t, err, ErrEventNotPublishable)
	ae, ok := apperr.As(err)
	require.True(t, ok)
	assert.Equal(t, apperr.Unprocessable, ae.Kind)
	assert.Equal(t, []uuid.UUID{w.venue.Sections[0], w.venue.Sections[2]}, ae.Details["sections"], "in the venue's section order")
	assert.Equal(t, "DRAFT", publishEventStatus(t, w.db, w.eventID))
	assert.Zero(t, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats WHERE event_id = $1", w.eventID))
}

func TestPublish_RejectsAnEventWithoutTiers(t *testing.T) {
	d := dbtest.Open(t)
	svc := NewPublishService(d, logging.Discard())
	org := seatfixture.User(t, d.Pool, "org@example.com", "organizer")
	// A venue without sections (broken data; imports always have seats):
	// nothing to map, so only the tier check can stop the publish.
	var venueID uuid.UUID
	require.NoError(t, d.Pool.QueryRow(context.Background(), `
		INSERT INTO venues (name, city, created_by, seat_count, width, height)
		VALUES ('Empty', 'Pune', $1, 1, 10, 10) RETURNING id`, org).Scan(&venueID))
	eventID := seatfixture.NewEvent(t, d.Pool, venueID, org, 24*time.Hour)

	_, err := svc.Publish(publishAs(org, identity.RoleOrganizer), eventID)

	require.ErrorIs(t, err, ErrEventNotPublishable)
	assert.ErrorContains(t, err, "no price tiers")
}

func TestPublish_RejectsEventsThatAreNotDrafts(t *testing.T) {
	for _, status := range []string{"PUBLISHED", "CANCELLED"} {
		t.Run(status, func(t *testing.T) {
			w := newPublishWorld(t)
			_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
			require.NoError(t, err)
			if status == "CANCELLED" {
				publishExec(t, w.db, "UPDATE events SET status = 'CANCELLED', cancelled_at = now() WHERE id = $1", w.eventID)
			}

			_, err = w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)

			require.ErrorIs(t, err, ErrPublishNotDraft)
			ae, _ := apperr.As(err)
			assert.Equal(t, "EVENT_NOT_EDITABLE", ae.Code)
			assert.Equal(t, 30, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats WHERE event_id = $1", w.eventID), "no second set of seats")
		})
	}
}

func TestPublish_RejectsAnEventThatAlreadyStarted(t *testing.T) {
	w := newPublishWorld(t)
	publishExec(t, w.db, "UPDATE events SET starts_at = now() - interval '1 minute', sale_opens_at = now() - interval '1 hour' WHERE id = $1", w.eventID)

	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)

	require.ErrorIs(t, err, ErrEventNotPublishable)
	assert.ErrorContains(t, err, "already started")
	assert.Equal(t, "DRAFT", publishEventStatus(t, w.db, w.eventID))
}

func TestPublish_WhoMayPublish(t *testing.T) {
	tests := []struct {
		name    string
		caller  func(w publishWorld, t *testing.T) context.Context
		event   func(w publishWorld) uuid.UUID
		wantErr error
	}{
		{"owner", func(w publishWorld, _ *testing.T) context.Context {
			return publishAs(w.organizer, identity.RoleOrganizer)
		},
			func(w publishWorld) uuid.UUID { return w.eventID }, nil},
		{"admin", func(w publishWorld, t *testing.T) context.Context {
			return publishAs(seatfixture.User(t, w.db.Pool, "admin@example.com", "admin"), identity.RoleAdmin)
		}, func(w publishWorld) uuid.UUID { return w.eventID }, nil},
		{"another organizer", func(w publishWorld, t *testing.T) context.Context {
			return publishAs(seatfixture.User(t, w.db.Pool, "other@example.com", "organizer"), identity.RoleOrganizer)
		}, func(w publishWorld) uuid.UUID { return w.eventID }, apperr.ErrForbidden},
		{"customer", func(w publishWorld, t *testing.T) context.Context {
			return publishAs(seatfixture.User(t, w.db.Pool, "cus@example.com", "customer"), identity.RoleCustomer)
		}, func(w publishWorld) uuid.UUID { return w.eventID }, apperr.ErrForbidden},
		{"nobody logged in", func(publishWorld, *testing.T) context.Context { return context.Background() },
			func(w publishWorld) uuid.UUID { return w.eventID }, apperr.ErrUnauthenticated},
		{"unknown event", func(w publishWorld, _ *testing.T) context.Context {
			return publishAs(w.organizer, identity.RoleOrganizer)
		},
			func(publishWorld) uuid.UUID { return uuid.New() }, ErrPublishEventNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newPublishWorld(t)

			_, err := w.svc.Publish(tt.caller(w, t), tt.event(w))

			if tt.wantErr == nil {
				require.NoError(t, err)
				assert.Equal(t, "PUBLISHED", publishEventStatus(t, w.db, w.eventID))
				return
			}
			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, "DRAFT", publishEventStatus(t, w.db, w.eventID))
			assert.Zero(t, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats"))
		})
	}
}

// A failure in the last statement (the status update) must also undo the
// 30 inserted seats: publishing is one transaction.
func TestPublish_FailureAfterInsertingSeatsLeavesNoSeats(t *testing.T) {
	w := newPublishWorld(t)
	publishExec(t, w.db, `
		CREATE FUNCTION fail_publish() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'injected failure'; END $$`)
	publishExec(t, w.db, `CREATE TRIGGER fail_publish BEFORE UPDATE ON events FOR EACH ROW EXECUTE FUNCTION fail_publish()`)

	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)

	require.ErrorContains(t, err, "injected failure")
	assert.Equal(t, "DRAFT", publishEventStatus(t, w.db, w.eventID))
	assert.Zero(t, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats"))
}

// If fewer seats are created than the venue has (here: its seat_count is
// wrong), nothing is published.
func TestPublish_SeatCountMismatchPublishesNothing(t *testing.T) {
	w := newPublishWorld(t)
	publishExec(t, w.db, "UPDATE venues SET seat_count = 31 WHERE id = $1", w.venue.ID)

	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)

	require.ErrorContains(t, err, "created 30 seats but the venue has 31")
	_, isAppErr := apperr.As(err)
	assert.False(t, isAppErr, "an internal error: the client sees only INTERNAL")
	assert.Equal(t, "DRAFT", publishEventStatus(t, w.db, w.eventID))
	assert.Zero(t, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats"))
}

// Two publishes at once: the row lock makes the second wait and then see
// PUBLISHED, so the seats are created exactly once.
func TestConcurrentPublish_CreatesSeatsOnce(t *testing.T) {
	w := newPublishWorld(t)
	ctx := publishAs(w.organizer, identity.RoleOrganizer)

	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			_, errs[i] = w.svc.Publish(ctx, w.eventID)
		})
	}
	close(start)
	wg.Wait()

	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		assert.ErrorIs(t, err, ErrPublishNotDraft)
	}
	assert.Equal(t, 1, ok)
	assert.Equal(t, 30, publishQueryInt(t, w.db, "SELECT count(*) FROM event_seats WHERE event_id = $1", w.eventID))
}

// The spec's claim (8.10): one INSERT ... SELECT publishes 20,000 seats in a
// fraction of a second. Logged for docs/steps/09-publish-seatmap.md.
func TestPublish_TwentyThousandSeats(t *testing.T) {
	d := dbtest.Open(t)
	svc := NewPublishService(d, logging.Discard())
	org := seatfixture.User(t, d.Pool, "org@example.com", "organizer")
	venue := seatfixture.NewVenue(t, d.Pool, org, 20, 1000)
	eventID := seatfixture.NewEvent(t, d.Pool, venue.ID, org, 30*24*time.Hour)
	for i, section := range venue.Sections {
		tier := seatfixture.NewTiers(t, d.Pool, eventID, seatfixture.Tier{Name: "Tier " + string(rune('A'+i)), PricePaise: 1000, SortOrder: i})
		seatfixture.MapSection(t, d.Pool, eventID, section, tier[0])
	}

	start := time.Now()
	res, err := svc.Publish(publishAs(org, identity.RoleOrganizer), eventID)
	elapsed := time.Since(start)

	require.NoError(t, err)
	assert.Equal(t, 20000, res.Seats)
	assert.Equal(t, 20000, publishQueryInt(t, d, "SELECT count(*) FROM event_seats WHERE event_id = $1 AND status = 'AVAILABLE'", eventID))
	t.Logf("published 20,000 seats in %s", elapsed)
	// Generous: about 3 s on Docker Desktop for Windows, where three
	// foreign-key checks per seat cost most of it (ADR-0016).
	assert.Less(t, elapsed, 15*time.Second)
}

// The publish transaction raises statement_timeout for itself only: with a
// pool limit far below what the insert needs, publishing still succeeds,
// and the connection keeps the pool's limit afterwards.
func TestPublish_OutlivesThePoolStatementTimeoutOnlyForItself(t *testing.T) {
	cfg := dbtest.Config(t)
	setup := dbtest.OpenWith(t, cfg) // normal limits, for the fixtures
	org := seatfixture.User(t, setup.Pool, "org@example.com", "organizer")
	venue := seatfixture.NewVenue(t, setup.Pool, org, 4, 1000)
	eventID := seatfixture.NewEvent(t, setup.Pool, venue.ID, org, 30*24*time.Hour)
	tier := seatfixture.NewTiers(t, setup.Pool, eventID, seatfixture.Tier{Name: "All", PricePaise: 1000})
	for _, section := range venue.Sections {
		seatfixture.MapSection(t, setup.Pool, eventID, section, tier[0])
	}

	cfg.StatementTimeout = 50 * time.Millisecond
	cfg.MaxConns = 1 // the check below must run on the connection publish used
	d := dbtest.OpenWith(t, cfg)
	svc := NewPublishService(d, logging.Discard())

	start := time.Now()
	_, err := svc.Publish(publishAs(org, identity.RoleOrganizer), eventID)
	require.NoError(t, err)
	t.Logf("published 4,000 seats in %s with a 50 ms pool statement timeout", time.Since(start))

	var timeout string
	require.NoError(t, d.Pool.QueryRow(context.Background(), "SHOW statement_timeout").Scan(&timeout))
	assert.Equal(t, "50ms", timeout)
}

// ---------- seat map ----------

func TestSeatMap_TiersInSortOrderAndEachSeatsTierIndex(t *testing.T) {
	w := newPublishWorld(t)
	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
	require.NoError(t, err)

	m, err := w.svc.SeatMap(context.Background(), w.eventID, nil)
	require.NoError(t, err)

	assert.Equal(t, w.eventID, m.EventID)
	assert.Equal(t, w.venue.ID, m.VenueID)
	assert.False(t, m.NotModified)
	require.Len(t, m.Tiers, 2)
	assert.Equal(t, SeatMapTier{ID: w.gold, Name: "Gold", PricePaise: 250000, Color: "#d4a017", SortOrder: 0}, m.Tiers[0])
	assert.Equal(t, "Silver", m.Tiers[1].Name)
	require.Len(t, m.SeatTier, 30)
	for i, tier := range m.SeatTier {
		want := 0 // Gold: sections 0 and 2
		if i >= 10 && i < 20 {
			want = 1 // Silver: section 1
		}
		assert.Equal(t, want, tier, "seat %d", i)
	}
	assert.Regexp(t, `^"[0-9a-f]{32}"$`, m.ETag, "a strong ETag")
}

func TestSeatMap_ETagIsStableAndSkipsTheSeatsWhenCurrent(t *testing.T) {
	w := newPublishWorld(t)
	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
	require.NoError(t, err)
	first, err := w.svc.SeatMap(context.Background(), w.eventID, nil)
	require.NoError(t, err)

	again, err := w.svc.SeatMap(context.Background(), w.eventID, func(string) bool { return false })
	require.NoError(t, err)
	assert.Equal(t, first.ETag, again.ETag)
	assert.Equal(t, first.SeatTier, again.SeatTier)

	var asked string
	cached, err := w.svc.SeatMap(context.Background(), w.eventID, func(etag string) bool { asked = etag; return true })
	require.NoError(t, err)
	assert.Equal(t, first.ETag, asked)
	assert.True(t, cached.NotModified)
	assert.Nil(t, cached.SeatTier)
	assert.Equal(t, first.ETag, cached.ETag)

	// Cancelling does not change the seat map; it stays public.
	publishExec(t, w.db, "UPDATE events SET status = 'CANCELLED', cancelled_at = now() WHERE id = $1", w.eventID)
	cancelled, err := w.svc.SeatMap(context.Background(), w.eventID, nil)
	require.NoError(t, err)
	assert.Equal(t, first.ETag, cancelled.ETag)
	assert.Equal(t, first.SeatTier, cancelled.SeatTier)
}

func TestSeatMap_DraftsAndUnknownEventsAreNotFound(t *testing.T) {
	w := newPublishWorld(t)

	_, err := w.svc.SeatMap(context.Background(), w.eventID, nil)
	require.ErrorIs(t, err, ErrSeatMapNotFound, "draft")

	_, err = w.svc.SeatMap(context.Background(), uuid.New(), nil)
	require.ErrorIs(t, err, ErrSeatMapNotFound, "unknown")
}

func TestSeatMapETag_DependsOnEventAndPublicationTime(t *testing.T) {
	id := uuid.New()
	at := time.Date(2026, 12, 16, 10, 0, 0, 123456000, time.UTC)

	assert.Equal(t, seatMapETag(id, at), seatMapETag(id, at))
	assert.NotEqual(t, seatMapETag(id, at), seatMapETag(uuid.New(), at))
	assert.NotEqual(t, seatMapETag(id, at), seatMapETag(id, at.Add(time.Microsecond)))
}
