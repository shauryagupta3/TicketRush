package inventory

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/seatfixture"
)

func newTestService(t *testing.T) (*Service, *db.DB, uuid.UUID) {
	t.Helper()
	d := dbtest.Open(t)
	org := seatfixture.User(t, d.Pool, "org@example.com", "organizer")
	return NewService(d), d, org
}

func exec(t *testing.T, d *db.DB, sql string, args ...any) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

// hold marks seats HELD the way step 11 will (a hold id and its expiry are
// required by event_seats_hold_check), bumping their versions.
func hold(t *testing.T, d *db.DB, eventID uuid.UUID, idx ...int) {
	t.Helper()
	exec(t, d, `UPDATE event_seats SET status = 'HELD', hold_id = gen_random_uuid(), held_until = now() + interval '8 minutes',
	            version = version + 1, updated_at = now()
	            WHERE event_id = $1 AND seat_idx = ANY($2)`, eventID, idx)
}

func sell(t *testing.T, d *db.DB, eventID uuid.UUID, idx ...int) {
	t.Helper()
	exec(t, d, `UPDATE event_seats SET status = 'SOLD', hold_id = NULL, held_until = NULL,
	            version = version + 2, updated_at = now()
	            WHERE event_id = $1 AND seat_idx = ANY($2)`, eventID, idx)
}

func TestSnapshot_OneCharacterAndOneVersionPerSeatInSeatOrder(t *testing.T) {
	svc, d, org := newTestService(t)
	eventID, _ := seatfixture.PublishedEvent(t, d.Pool, org, 2, 4)
	hold(t, d, eventID, 1, 6)
	sell(t, d, eventID, 2, 7)
	var dbNow time.Time
	require.NoError(t, d.Pool.QueryRow(context.Background(), "SELECT now()").Scan(&dbNow))

	snap, err := svc.Snapshot(context.Background(), eventID)

	require.NoError(t, err)
	assert.Equal(t, eventID, snap.EventID)
	assert.Equal(t, "AHSAAAHS", snap.Status)
	assert.Equal(t, []int64{0, 1, 2, 0, 0, 0, 1, 2}, snap.Versions)
	assert.WithinDuration(t, dbNow, snap.AsOf, 5*time.Second, "as_of is the database clock")
	assert.Equal(t, time.UTC, snap.AsOf.Location())
}

func TestSnapshot_CancelledEventsStillShowTheirSeats(t *testing.T) {
	svc, d, org := newTestService(t)
	eventID, _ := seatfixture.PublishedEvent(t, d.Pool, org, 1, 3)
	sell(t, d, eventID, 0)
	exec(t, d, "UPDATE events SET status = 'CANCELLED', cancelled_at = now() WHERE id = $1", eventID)

	snap, err := svc.Snapshot(context.Background(), eventID)

	require.NoError(t, err)
	assert.Equal(t, "SAA", snap.Status)
}

func TestSnapshot_DraftsAndUnknownEventsAreNotFound(t *testing.T) {
	svc, d, org := newTestService(t)
	venue := seatfixture.NewVenue(t, d.Pool, org, 1, 3)
	draft := seatfixture.NewEvent(t, d.Pool, venue.ID, org, 24*time.Hour)

	_, err := svc.Snapshot(context.Background(), draft)
	require.ErrorIs(t, err, ErrEventNotFound)

	_, err = svc.Snapshot(context.Background(), uuid.New())
	require.ErrorIs(t, err, ErrEventNotFound)
}

// Measures the 20,000-seat snapshot for docs/steps/09-publish-seatmap.md.
func TestSnapshot_TwentyThousandSeats(t *testing.T) {
	svc, d, org := newTestService(t)
	eventID, _ := seatfixture.PublishedEvent(t, d.Pool, org, 20, 1000)
	hold(t, d, eventID, 5, 19999)
	sell(t, d, eventID, 0)
	ctx := context.Background()
	_, err := svc.Snapshot(ctx, eventID) // warm up connection and caches
	require.NoError(t, err)

	const runs = 10
	start := time.Now()
	var snap Snapshot
	for range runs {
		snap, err = svc.Snapshot(ctx, eventID)
		require.NoError(t, err)
	}
	perRead := time.Since(start) / runs

	require.Len(t, snap.Status, 20000)
	require.Len(t, snap.Versions, 20000)
	assert.Equal(t, "SAAAAH", snap.Status[:6])
	assert.Equal(t, byte('H'), snap.Status[19999])
	assert.Equal(t, 19997, strings.Count(snap.Status, "A"))
	t.Logf("20,000-seat snapshot: %s per read (average of %d)", perRead, runs)
	allocs := testing.AllocsPerRun(3, func() { _, _ = svc.Snapshot(ctx, eventID) })
	t.Logf("20,000-seat snapshot: %.0f allocations per read (driver and sqlc included)", allocs)
}

func TestSoldOut(t *testing.T) {
	svc, d, org := newTestService(t)
	ctx := context.Background()
	available, _ := seatfixture.PublishedEvent(t, d.Pool, org, 1, 3)
	soldOut, _ := seatfixture.PublishedEvent(t, d.Pool, org, 1, 3)
	sell(t, d, soldOut, 0, 1, 2)
	lastHeld, _ := seatfixture.PublishedEvent(t, d.Pool, org, 1, 3)
	sell(t, d, lastHeld, 0, 1)
	hold(t, d, lastHeld, 2)
	venue := seatfixture.NewVenue(t, d.Pool, org, 1, 3)
	draft := seatfixture.NewEvent(t, d.Pool, venue.ID, org, 24*time.Hour)
	unknown := uuid.New()

	got, err := svc.SoldOut(ctx, []uuid.UUID{available, soldOut, lastHeld, draft, unknown})

	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]bool{
		available: false,
		soldOut:   true,
		lastHeld:  false, // a held seat may still come back
		draft:     false, // no seats
		unknown:   false,
	}, got)

	empty, err := svc.SoldOut(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestHandler_GetSeatStatus(t *testing.T) {
	svc, d, org := newTestService(t)
	eventID, _ := seatfixture.PublishedEvent(t, d.Pool, org, 1, 4)
	hold(t, d, eventID, 3)
	h := NewHandler(svc)

	res, err := h.GetSeatStatus(context.Background(), apigen.GetSeatStatusRequestObject{EventId: eventID})

	require.NoError(t, err)
	ok, isOK := res.(apigen.GetSeatStatus200JSONResponse)
	require.True(t, isOK, "%T", res)
	assert.Equal(t, "no-store", *ok.Headers.CacheControl)
	assert.Equal(t, "AAAH", ok.Body.Status)
	assert.Equal(t, []int64{0, 0, 0, 1}, ok.Body.Versions)
	assert.Equal(t, eventID, ok.Body.EventId)

	_, err = h.GetSeatStatus(context.Background(), apigen.GetSeatStatusRequestObject{EventId: uuid.New()})
	require.ErrorIs(t, err, ErrEventNotFound)
}
