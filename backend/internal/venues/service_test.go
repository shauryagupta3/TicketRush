package venues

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
)

func newTestService(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	d := dbtest.Open(t)
	return NewService(d, logging.Discard()), d
}

// asUser inserts a user with role (venues.created_by needs a real user) and
// returns a context in which that user is the caller.
func asUser(t *testing.T, d *db.DB, role identity.Role) context.Context {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, d.Pool.QueryRow(context.Background(),
		"INSERT INTO users (email, password_hash, role) VALUES ($1, 'x', $2) RETURNING id",
		uuid.NewString()+"@example.com", string(role)).Scan(&id))
	return identity.With(context.Background(), identity.Principal{UserID: id, Role: role})
}

func queryInt(t *testing.T, d *db.DB, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, d.Pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

func TestImport_StoresVenueSectionsAndSeats(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleOrganizer)
	caller, _ := identity.From(ctx)

	in := grid(2, 3, 4)
	in.Name = " Test Hall "
	v, err := svc.Import(ctx, in)
	require.NoError(t, err)

	assert.NotEqual(t, uuid.Nil, v.ID)
	assert.Equal(t, "Test Hall", v.Name)
	assert.Equal(t, 24, v.SeatCount)
	assert.Equal(t, 10, v.Width)
	assert.Equal(t, 3, v.Height)
	assert.WithinDuration(t, time.Now(), v.CreatedAt, time.Minute)
	require.Len(t, v.Sections, 2)
	assert.Equal(t, "Section 1", v.Sections[0].Name)
	assert.Equal(t, 0, v.Sections[0].SortOrder)
	assert.Equal(t, 12, v.Sections[0].SeatCount)
	assert.Equal(t, 1, v.Sections[1].SortOrder)

	// What Import returned is what a later read sees.
	got, err := svc.Venue(context.Background(), v.ID)
	require.NoError(t, err)
	assert.Equal(t, v, got)

	assert.Equal(t, 1, queryInt(t, d, "SELECT count(*) FROM venues WHERE id = $1 AND created_by = $2", v.ID, caller.UserID))
	assert.Equal(t, 24, queryInt(t, d, "SELECT count(*) FROM venue_seats WHERE venue_id = $1", v.ID))
	// seat_idx is 0..n-1 without gaps, in input order.
	assert.Equal(t, 0, queryInt(t, d, "SELECT min(seat_idx) FROM venue_seats WHERE venue_id = $1", v.ID))
	assert.Equal(t, 23, queryInt(t, d, "SELECT max(seat_idx) FROM venue_seats WHERE venue_id = $1", v.ID))
	assert.Equal(t, 12, queryInt(t, d, `SELECT seat_idx FROM venue_seats s JOIN venue_sections sec ON sec.id = s.section_id
		WHERE s.venue_id = $1 AND sec.sort_order = 1 AND s.row_label = 'A' AND s.seat_number = 1`, v.ID))
}

func TestImport_OnlyOrganizersAndAdmins(t *testing.T) {
	svc, d := newTestService(t)

	_, err := svc.Import(context.Background(), grid(1, 1, 1))
	assert.ErrorIs(t, err, apperr.ErrUnauthenticated)

	_, err = svc.Import(asUser(t, d, identity.RoleCustomer), grid(1, 1, 1))
	assert.ErrorIs(t, err, apperr.ErrForbidden)

	_, err = svc.Import(asUser(t, d, identity.RoleAdmin), grid(1, 1, 1))
	assert.NoError(t, err)
	assert.Equal(t, 1, queryInt(t, d, "SELECT count(*) FROM venues"))
}

func TestImport_InvalidLayoutWritesNothing(t *testing.T) {
	svc, d := newTestService(t)
	in := grid(2, 2, 2)
	in.Sections[1].Name = in.Sections[0].Name

	_, err := svc.Import(asUser(t, d, identity.RoleOrganizer), in)
	assert.Contains(t, fieldsOf(t, err), "sections.1.name")
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM venues"))
}

// A failure after the venue and sections were inserted (here: the seat COPY
// hits a unique constraint that validate would normally have caught) must
// roll back the whole import.
func TestImport_RollsBackEverythingWhenSeatsFail(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleOrganizer)
	caller, _ := identity.From(ctx)

	p, err := validate(grid(2, 2, 2))
	require.NoError(t, err)
	p.seats[1].number = p.seats[0].number // same row, same number: bypasses validate

	_, err = svc.insert(ctx, caller.UserID, p)
	require.ErrorIs(t, err, apperr.ErrValidation, "the constraint violation is reported as a validation error")
	assert.True(t, db.IsUniqueViolation(err, "venue_seats_section_row_number_key"))

	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM venues"))
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM venue_sections"))
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM venue_seats"))
}

func TestImport_TwentyThousandSeats(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleOrganizer)
	in := grid(40, 50, 10) // 20,000 seats

	start := time.Now()
	_, err := validate(in)
	require.NoError(t, err)
	t.Logf("validated %d seats in %s", MaxSeats, time.Since(start))

	start = time.Now()
	v, err := svc.Import(ctx, in)
	elapsed := time.Since(start)
	require.NoError(t, err)
	t.Logf("imported %d seats in %s (validation + one transaction with COPY)", v.SeatCount, elapsed)

	assert.Equal(t, MaxSeats, v.SeatCount)
	assert.Equal(t, MaxSeats, queryInt(t, d, "SELECT count(*) FROM venue_seats WHERE venue_id = $1", v.ID))
	// Generous bound: it takes well under a second; this only catches a
	// regression to row-by-row inserts.
	assert.Less(t, elapsed, 10*time.Second)

	start = time.Now()
	l, err := svc.Layout(context.Background(), v.ID)
	require.NoError(t, err)
	t.Logf("read the %d-seat layout in %s", len(l.SeatX), time.Since(start))
	require.Len(t, l.SeatX, MaxSeats)
	assert.Len(t, l.Sections, 40)
	for i := range MaxSeats {
		// grid puts seat i of the input at a position computable from i.
		sec, rest := i/500, i%500
		row, n := rest/10, rest%10
		if l.SeatSection[i] != sec || l.SeatRow[i] != rowLabel(row) || l.SeatNumber[i] != n+1 || l.SeatX[i] != sec*12+n || l.SeatY[i] != row {
			t.Fatalf("seat_idx %d is out of order: section %d row %s number %d at (%d, %d)",
				i, l.SeatSection[i], l.SeatRow[i], l.SeatNumber[i], l.SeatX[i], l.SeatY[i])
		}
	}
}

func TestImport_ParallelImportsDoNotInterfere(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleOrganizer)

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Go(func() {
			_, err := svc.Import(ctx, grid(3, 10, 20))
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		assert.NoError(t, err)
	}
	assert.Equal(t, 5, queryInt(t, d, "SELECT count(*) FROM venues"))
	assert.Equal(t, 5*600, queryInt(t, d, "SELECT count(*) FROM venue_seats"))
}

func TestList_NewestFirst(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleOrganizer)

	_, err := svc.List(context.Background())
	assert.ErrorIs(t, err, apperr.ErrUnauthenticated)
	_, err = svc.List(asUser(t, d, identity.RoleCustomer))
	assert.ErrorIs(t, err, apperr.ErrForbidden)

	empty, err := svc.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, empty)

	var ids []uuid.UUID
	for _, name := range []string{"First", "Second", "Third"} {
		in := grid(1, 1, 2)
		in.Name = name
		v, err := svc.Import(ctx, in)
		require.NoError(t, err)
		ids = append(ids, v.ID)
	}
	// Another organizer sees every venue: they are a shared catalogue.
	list, err := svc.List(asUser(t, d, identity.RoleOrganizer))
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, []string{"Third", "Second", "First"}, []string{list[0].Name, list[1].Name, list[2].Name})
	assert.Equal(t, ids[2], list[0].ID)
	assert.Equal(t, 2, list[0].SeatCount)
	assert.Equal(t, "Pune", list[0].City)
}

func TestGet(t *testing.T) {
	svc, d := newTestService(t)
	ctx := asUser(t, d, identity.RoleAdmin)
	v, err := svc.Import(ctx, grid(3, 2, 5))
	require.NoError(t, err)

	got, err := svc.Get(ctx, v.ID)
	require.NoError(t, err)
	assert.Equal(t, v, got)

	_, err = svc.Get(asUser(t, d, identity.RoleCustomer), v.ID)
	assert.ErrorIs(t, err, apperr.ErrForbidden)

	_, err = svc.Get(ctx, uuid.New())
	assert.ErrorIs(t, err, ErrVenueNotFound)
}

// Venue is the read API other modules (events) call without a logged-in
// caller in the context.
func TestVenue_ReadAPIForOtherModules(t *testing.T) {
	svc, d := newTestService(t)
	v, err := svc.Import(asUser(t, d, identity.RoleOrganizer), grid(2, 1, 3))
	require.NoError(t, err)

	got, err := svc.Venue(context.Background(), v.ID)
	require.NoError(t, err)
	assert.Equal(t, v.ID, got.ID)
	assert.Equal(t, 6, got.SeatCount)
	require.Len(t, got.Sections, 2)
	assert.Equal(t, Section{ID: v.Sections[1].ID, Name: "Section 2", SortOrder: 1, SeatCount: 3}, got.Sections[1])

	_, err = svc.Venue(context.Background(), uuid.New())
	require.ErrorIs(t, err, ErrVenueNotFound)
	ae, _ := apperr.As(err)
	assert.Equal(t, apperr.NotFound, ae.Kind)
}

func TestLayout(t *testing.T) {
	svc, d := newTestService(t)
	in := NewVenue{Name: "Small", City: "Pune", Sections: []NewSection{
		{Name: "Balcony", Rows: []NewRow{{Label: "A", Seats: []NewSeat{{Number: 2, X: 7, Y: 9}, {Number: 1, X: 5, Y: 9}}}}},
		{Name: "Floor", Rows: []NewRow{
			{Label: "A", Seats: []NewSeat{{Number: 1, X: 0, Y: 0}}},
			{Label: "B", Seats: []NewSeat{{Number: 1, X: 0, Y: 1}}},
		}},
	}}
	v, err := svc.Import(asUser(t, d, identity.RoleOrganizer), in)
	require.NoError(t, err)

	l, err := svc.Layout(context.Background(), v.ID)
	require.NoError(t, err)
	assert.Equal(t, Layout{
		VenueID:     v.ID,
		Width:       8,
		Height:      10,
		Sections:    []string{"Balcony", "Floor"},
		SeatSection: []int{0, 0, 1, 1},
		SeatRow:     []string{"A", "A", "A", "B"},
		SeatNumber:  []int{2, 1, 1, 1},
		SeatX:       []int{7, 5, 0, 0},
		SeatY:       []int{9, 9, 0, 1},
	}, l)

	_, err = svc.Layout(context.Background(), uuid.New())
	assert.ErrorIs(t, err, ErrVenueNotFound)
}
