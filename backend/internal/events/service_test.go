package events

import (
	"context"
	"fmt"
	"slices"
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

// ---------- fixtures ----------

// venueFixture is a venue inserted with SQL: the venues module (step 07) is
// built in parallel, so its code cannot be used here.
type venueFixture struct {
	id       uuid.UUID
	sections []uuid.UUID // in the venue's section order
}

type fixture struct {
	svc   *Service
	d     *db.DB
	seats *fakeSeats

	orgID, org2ID, adminID uuid.UUID
	org, org2, admin       context.Context
	customer               context.Context

	pune   venueFixture // sections Floor, Balcony
	mumbai venueFixture // section Lawn
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	d := dbtest.Open(t)
	seats := &fakeSeats{soldOut: map[uuid.UUID]bool{}}
	f := &fixture{svc: NewService(d, seats, logging.Discard()), d: d, seats: seats}

	f.orgID = insertUser(t, d, "org@example.com", identity.RoleOrganizer)
	f.org2ID = insertUser(t, d, "org2@example.com", identity.RoleOrganizer)
	f.adminID = insertUser(t, d, "admin@example.com", identity.RoleAdmin)
	customerID := insertUser(t, d, "customer@example.com", identity.RoleCustomer)
	f.org = as(f.orgID, identity.RoleOrganizer)
	f.org2 = as(f.org2ID, identity.RoleOrganizer)
	f.admin = as(f.adminID, identity.RoleAdmin)
	f.customer = as(customerID, identity.RoleCustomer)

	f.pune = insertVenue(t, d, f.adminID, "Demo Arena", "Pune", "Floor", "Balcony")
	f.mumbai = insertVenue(t, d, f.adminID, "Sea Lawn", "Mumbai", "Lawn")
	return f
}

func as(id uuid.UUID, role identity.Role) context.Context {
	return identity.With(context.Background(), identity.Principal{UserID: id, Role: role})
}

func exec(t *testing.T, d *db.DB, sql string, args ...any) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func queryInt(t *testing.T, d *db.DB, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, d.Pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

func insertUser(t *testing.T, d *db.DB, email string, role identity.Role) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, d.Pool.QueryRow(context.Background(),
		"INSERT INTO users (email, password_hash, role) VALUES ($1, 'not-a-hash', $2) RETURNING id", email, string(role)).Scan(&id))
	return id
}

// insertVenue creates a venue whose sections each have two seats.
func insertVenue(t *testing.T, d *db.DB, createdBy uuid.UUID, name, city string, sections ...string) venueFixture {
	t.Helper()
	ctx := context.Background()
	v := venueFixture{}
	require.NoError(t, d.Pool.QueryRow(ctx,
		"INSERT INTO venues (name, city, created_by, seat_count, width, height) VALUES ($1, $2, $3, $4, 100, 100) RETURNING id",
		name, city, createdBy, 2*len(sections)).Scan(&v.id))
	for i, s := range sections {
		var sid uuid.UUID
		require.NoError(t, d.Pool.QueryRow(ctx,
			"INSERT INTO venue_sections (venue_id, name, sort_order) VALUES ($1, $2, $3) RETURNING id", v.id, s, i).Scan(&sid))
		for n := range 2 {
			exec(t, d, "INSERT INTO venue_seats (venue_id, section_id, seat_idx, row_label, seat_number, x, y) VALUES ($1, $2, $3, 'A', $4, $5, $6)",
				v.id, sid, 2*i+n, n+1, n*10, i*10)
		}
		v.sections = append(v.sections, sid)
	}
	return v
}

// publish makes a draft published the way step 09 will (status, time, seat
// count), without the seats, which are not this module's concern.
func publish(t *testing.T, d *db.DB, id uuid.UUID) {
	t.Helper()
	exec(t, d, "UPDATE events SET status = 'PUBLISHED', published_at = now(), seat_total = 4 WHERE id = $1", id)
}

func cancel(t *testing.T, d *db.DB, id uuid.UUID) {
	t.Helper()
	exec(t, d, "UPDATE events SET status = 'CANCELLED', published_at = coalesce(published_at, now()), seat_total = coalesce(seat_total, 4), cancelled_at = now() WHERE id = $1", id)
}

// newEvent is a valid draft at venue: it starts in 30 days, its sale opens in 10.
func newEvent(venue uuid.UUID, title string) NewEvent {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return NewEvent{
		VenueID:     venue,
		Title:       title,
		Description: "A night to remember.",
		Category:    "music",
		StartsAt:    now.Add(30 * 24 * time.Hour),
		SaleOpensAt: now.Add(10 * 24 * time.Hour),
	}
}

func (f *fixture) create(t *testing.T, ctx context.Context, in NewEvent) Detail {
	t.Helper()
	d, err := f.svc.Create(ctx, in)
	require.NoError(t, err)
	return d
}

// fieldErrors returns details.fields of a VALIDATION_FAILED error.
func fieldErrors(t *testing.T, err error) map[string]string {
	t.Helper()
	require.ErrorIs(t, err, apperr.ErrValidation)
	ae, ok := apperr.As(err)
	require.True(t, ok)
	fields, ok := ae.Details["fields"].(map[string]string)
	require.True(t, ok, "details: %v", ae.Details)
	return fields
}

type fakeSeats struct {
	mu      sync.Mutex
	soldOut map[uuid.UUID]bool
	asked   []uuid.UUID
}

func (s *fakeSeats) SoldOut(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, ids...)
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		out[id] = s.soldOut[id]
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }

// ---------- create ----------

func TestCreate_StoresDraftWithDefaults(t *testing.T) {
	f := newFixture(t)
	in := newEvent(f.pune.id, "  Rock Night  ")

	d := f.create(t, f.org, in)

	assert.Equal(t, "Rock Night", d.Title, "titles are trimmed")
	assert.Equal(t, StatusDraft, d.Status)
	assert.Equal(t, SaleDraft, d.SaleState)
	assert.Equal(t, f.orgID, d.OrganizerID)
	assert.Equal(t, Venue{ID: f.pune.id, Name: "Demo Arena", City: "Pune"}, d.Venue)
	assert.True(t, in.StartsAt.Equal(d.StartsAt))
	assert.True(t, in.SaleOpensAt.Equal(d.SaleOpensAt))
	assert.False(t, d.HighDemand)
	assert.Equal(t, DefaultAdmissionRate, d.AdmissionRate)
	assert.Equal(t, DefaultAdmissionCap, d.AdmissionCap)
	assert.Nil(t, d.SeatTotal)
	assert.Nil(t, d.PriceFromPaise)
	assert.Nil(t, d.PublishedAt)
	assert.NotNil(t, d.Tiers)
	assert.Empty(t, d.Tiers)
	assert.Empty(t, d.SectionTiers)
	assert.WithinDuration(t, time.Now(), d.ServerTime, time.Minute)
	assert.Equal(t, time.UTC, d.ServerTime.Location())
}

func TestCreate_KeepsGivenOptionalFields(t *testing.T) {
	f := newFixture(t)
	in := newEvent(f.pune.id, "Big Sale")
	in.HighDemand, in.AdmissionRate, in.AdmissionCap = ptr(true), ptr(50), ptr(2000)

	d := f.create(t, f.admin, in)

	assert.True(t, d.HighDemand)
	assert.Equal(t, 50, d.AdmissionRate)
	assert.Equal(t, 2000, d.AdmissionCap)
	assert.Equal(t, f.adminID, d.OrganizerID, "an admin creating an event owns it")
}

func TestCreate_OnlyOrganizersAndAdmins(t *testing.T) {
	f := newFixture(t)

	_, err := f.svc.Create(f.customer, newEvent(f.pune.id, "Nope"))
	require.ErrorIs(t, err, apperr.ErrForbidden)

	_, err = f.svc.Create(context.Background(), newEvent(f.pune.id, "Nope"))
	require.ErrorIs(t, err, apperr.ErrUnauthenticated)

	assert.Equal(t, 0, queryInt(t, f.d, "SELECT count(*) FROM events"))
}

func TestCreate_Validation(t *testing.T) {
	f := newFixture(t)
	now := time.Now().UTC()

	tests := []struct {
		name   string
		edit   func(*NewEvent)
		fields map[string]string
	}{
		{"unknown venue", func(e *NewEvent) { e.VenueID = uuid.New() }, map[string]string{"venue_id": "is not a known venue"}},
		{"starts in the past", func(e *NewEvent) {
			e.StartsAt, e.SaleOpensAt = now.Add(-time.Hour), now.Add(-2*time.Hour)
		}, map[string]string{"starts_at": "must be in the future"}},
		{"sale opens at the start", func(e *NewEvent) { e.SaleOpensAt = e.StartsAt }, map[string]string{"sale_opens_at": "must be before starts_at"}},
		{"sale opens after the start", func(e *NewEvent) { e.SaleOpensAt = e.StartsAt.Add(time.Hour) }, map[string]string{"sale_opens_at": "must be before starts_at"}},
		{"blank title", func(e *NewEvent) { e.Title = "   " }, map[string]string{"title": "must not be blank"}},
		{"unknown category (schema bypassed)", func(e *NewEvent) { e.Category = "opera" }, map[string]string{"category": "is not a known category"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := newEvent(f.pune.id, "Valid")
			tt.edit(&in)
			_, err := f.svc.Create(f.org, in)
			assert.Equal(t, tt.fields, fieldErrors(t, err))
		})
	}
	assert.Equal(t, 0, queryInt(t, f.d, "SELECT count(*) FROM events"))
}

// ---------- update ----------

func TestUpdate_DraftChangesEveryField(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Old"))
	var before time.Time
	require.NoError(t, f.d.Pool.QueryRow(context.Background(), "SELECT updated_at FROM events WHERE id = $1", ev.ID).Scan(&before))

	starts := ev.StartsAt.Add(24 * time.Hour)
	opens := ev.SaleOpensAt.Add(-24 * time.Hour)
	d, err := f.svc.Update(f.org, ev.ID, EventChanges{
		Title:         ptr(" New "),
		Description:   ptr("Changed."),
		Category:      ptr("comedy"),
		StartsAt:      &starts,
		SaleOpensAt:   &opens,
		HighDemand:    ptr(true),
		AdmissionRate: ptr(7),
		AdmissionCap:  ptr(70),
	})
	require.NoError(t, err)

	assert.Equal(t, "New", d.Title)
	assert.Equal(t, "Changed.", d.Description)
	assert.Equal(t, "comedy", d.Category)
	assert.True(t, starts.Equal(d.StartsAt))
	assert.True(t, opens.Equal(d.SaleOpensAt))
	assert.True(t, d.HighDemand)
	assert.Equal(t, 7, d.AdmissionRate)
	assert.Equal(t, 70, d.AdmissionCap)
	assert.Equal(t, 1, queryInt(t, f.d, "SELECT count(*) FROM events WHERE id = $1 AND updated_at > $2", ev.ID, before))
}

func TestUpdate_OnlyPresentFieldsChange(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Keep"))

	d, err := f.svc.Update(f.org, ev.ID, EventChanges{Description: ptr("Only this.")})
	require.NoError(t, err)

	assert.Equal(t, "Keep", d.Title)
	assert.Equal(t, "Only this.", d.Description)
	assert.True(t, ev.StartsAt.Equal(d.StartsAt))
}

func TestUpdate_DraftScheduleMustStayValid(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Schedule"))

	// Moving the start before the (unchanged) sale opening.
	early := ev.SaleOpensAt.Add(-time.Hour)
	_, err := f.svc.Update(f.org, ev.ID, EventChanges{StartsAt: &early})
	assert.Equal(t, map[string]string{"sale_opens_at": "must be before starts_at"}, fieldErrors(t, err))

	// Moving the start into the past.
	past, pastSale := time.Now().Add(-time.Hour), time.Now().Add(-2*time.Hour)
	_, err = f.svc.Update(f.org, ev.ID, EventChanges{StartsAt: &past, SaleOpensAt: &pastSale})
	assert.Equal(t, map[string]string{"starts_at": "must be in the future"}, fieldErrors(t, err))

	// A draft whose start has passed cannot change other fields without
	// moving the start.
	exec(t, f.d, "UPDATE events SET starts_at = now() - interval '1 hour', sale_opens_at = now() - interval '2 hours' WHERE id = $1", ev.ID)
	_, err = f.svc.Update(f.org, ev.ID, EventChanges{Title: ptr("Too late")})
	assert.Equal(t, map[string]string{"starts_at": "must be in the future"}, fieldErrors(t, err))

	_, err = f.svc.Update(f.org, ev.ID, EventChanges{Title: ptr("  ")})
	assert.Contains(t, fieldErrors(t, err), "title")
}

func TestUpdate_PublishedOnlyAdmission(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Live"))
	publish(t, f.d, ev.ID)

	d, err := f.svc.Update(f.org, ev.ID, EventChanges{AdmissionRate: ptr(99)})
	require.NoError(t, err)
	assert.Equal(t, 99, d.AdmissionRate)
	assert.Equal(t, DefaultAdmissionCap, d.AdmissionCap)

	d, err = f.svc.Update(f.org, ev.ID, EventChanges{AdmissionCap: ptr(5000)})
	require.NoError(t, err)
	assert.Equal(t, 99, d.AdmissionRate)
	assert.Equal(t, 5000, d.AdmissionCap)

	for name, ch := range map[string]EventChanges{
		"title":                  {Title: ptr("Renamed")},
		"description":            {Description: ptr("x")},
		"category":               {Category: ptr("sports")},
		"high demand":            {HighDemand: ptr(true)},
		"starts_at":              {StartsAt: ptr(ev.StartsAt.Add(time.Hour))},
		"sale_opens_at":          {SaleOpensAt: ptr(ev.SaleOpensAt.Add(time.Hour))},
		"admission with another": {AdmissionRate: ptr(1), Title: ptr("Renamed")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.Update(f.org, ev.ID, ch)
			require.ErrorIs(t, err, ErrEventNotEditable)
		})
	}

	got, err := f.svc.GetOwn(f.org, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, "Live", got.Title, "a refused change changes nothing")
	assert.Equal(t, 99, got.AdmissionRate)
}

func TestUpdate_CancelledNothing(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Gone"))
	publish(t, f.d, ev.ID)
	cancel(t, f.d, ev.ID)

	_, err := f.svc.Update(f.org, ev.ID, EventChanges{AdmissionRate: ptr(5)})
	require.ErrorIs(t, err, ErrEventNotEditable)
	_, err = f.svc.Update(f.admin, ev.ID, EventChanges{Title: ptr("x")})
	require.ErrorIs(t, err, ErrEventNotEditable)
}

func TestUpdate_Access(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Mine"))

	_, err := f.svc.Update(f.org2, ev.ID, EventChanges{Title: ptr("Stolen")})
	require.ErrorIs(t, err, apperr.ErrForbidden)

	_, err = f.svc.Update(f.customer, ev.ID, EventChanges{Title: ptr("Stolen")})
	require.ErrorIs(t, err, apperr.ErrForbidden)

	_, err = f.svc.Update(f.org, uuid.New(), EventChanges{Title: ptr("Nothing")})
	require.ErrorIs(t, err, apperr.ErrNotFound)

	d, err := f.svc.Update(f.admin, ev.ID, EventChanges{Title: ptr("Fixed by admin")})
	require.NoError(t, err)
	assert.Equal(t, "Fixed by admin", d.Title)
	assert.Equal(t, f.orgID, d.OrganizerID, "an admin's edit does not change the owner")
}

// TestConcurrentUpdate_NoLostUpdates runs edits of different fields at the
// same time. Each edit merges its fields into the row it read; without the
// row lock, one edit would write back the other's old values.
func TestConcurrentUpdate_NoLostUpdates(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Busy"))

	for round := range 5 {
		changes := []EventChanges{
			{Title: ptr(fmt.Sprintf("Title %d", round))},
			{Description: ptr(fmt.Sprintf("Description %d", round))},
			{Category: ptr([]string{"sports", "comedy", "theatre", "conference", "other"}[round])},
			{HighDemand: ptr(round%2 == 0)},
			{AdmissionRate: ptr(100 + round)},
			{AdmissionCap: ptr(1000 + round)},
		}
		var wg sync.WaitGroup
		errs := make([]error, len(changes))
		start := make(chan struct{})
		for i, ch := range changes {
			wg.Go(func() {
				<-start
				_, errs[i] = f.svc.Update(f.org, ev.ID, ch)
			})
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}

		d, err := f.svc.GetOwn(f.org, ev.ID)
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("Title %d", round), d.Title, "round %d", round)
		assert.Equal(t, fmt.Sprintf("Description %d", round), d.Description, "round %d", round)
		assert.Equal(t, *changes[2].Category, d.Category, "round %d", round)
		assert.Equal(t, round%2 == 0, d.HighDemand, "round %d", round)
		assert.Equal(t, 100+round, d.AdmissionRate, "round %d", round)
		assert.Equal(t, 1000+round, d.AdmissionCap, "round %d", round)
	}
}

// TestConcurrentUpdate_ScheduleStaysValid sends two edits that are each
// valid against the stored row but invalid together. The second one to get
// the lock must see the first one's result and be refused.
func TestConcurrentUpdate_ScheduleStaysValid(t *testing.T) {
	f := newFixture(t)
	for round := range 5 {
		ev := f.create(t, f.org, newEvent(f.pune.id, fmt.Sprintf("Race %d", round)))
		laterSale := ev.StartsAt.Add(-5 * 24 * time.Hour)      // valid with the old start
		earlierStart := ev.SaleOpensAt.Add(5 * 24 * time.Hour) // valid with the old sale opening, before laterSale

		var wg sync.WaitGroup
		var errA, errB error
		start := make(chan struct{})
		wg.Go(func() {
			<-start
			_, errA = f.svc.Update(f.org, ev.ID, EventChanges{SaleOpensAt: &laterSale})
		})
		wg.Go(func() {
			<-start
			_, errB = f.svc.Update(f.org, ev.ID, EventChanges{StartsAt: &earlierStart})
		})
		close(start)
		wg.Wait()

		failed := 0
		for _, err := range []error{errA, errB} {
			if err != nil {
				failed++
				assert.Contains(t, fieldErrors(t, err), "sale_opens_at")
			}
		}
		assert.Equal(t, 1, failed, "round %d: exactly one edit must lose", round)
		assert.Equal(t, 1, queryInt(t, f.d, "SELECT count(*) FROM events WHERE id = $1 AND sale_opens_at < starts_at", ev.ID))
	}
}

// ---------- tiers ----------

func goldSilver(v venueFixture) TiersInput {
	return TiersInput{
		Tiers: []TierInput{
			{Name: "Gold", PricePaise: 250000, Color: "#d4a017"},
			{Name: "Silver", PricePaise: 100000, Color: "#c0c0c0"},
		},
		// Listed in reverse venue order: the response follows the venue's order.
		Sections: []SectionInput{{SectionID: v.sections[1], Tier: "silver"}, {SectionID: v.sections[0], Tier: "GOLD"}},
	}
}

func TestSetTiers_ReplacesTiersAndMapping(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Tiered"))

	d, err := f.svc.SetTiers(f.org, ev.ID, goldSilver(f.pune))
	require.NoError(t, err)

	require.Len(t, d.Tiers, 2)
	assert.Equal(t, "Gold", d.Tiers[0].Name)
	assert.Equal(t, int64(250000), d.Tiers[0].PricePaise)
	assert.Equal(t, "#d4a017", d.Tiers[0].Color)
	assert.Equal(t, 0, d.Tiers[0].SortOrder)
	assert.Equal(t, "Silver", d.Tiers[1].Name)
	assert.Equal(t, 1, d.Tiers[1].SortOrder)
	assert.Equal(t, []SectionTier{
		{SectionID: f.pune.sections[0], SectionName: "Floor", TierID: d.Tiers[0].ID},
		{SectionID: f.pune.sections[1], SectionName: "Balcony", TierID: d.Tiers[1].ID},
	}, d.SectionTiers)
	require.NotNil(t, d.PriceFromPaise)
	assert.Equal(t, int64(100000), *d.PriceFromPaise)

	// Replace with one tier covering one section: nothing of the old set remains.
	d, err = f.svc.SetTiers(f.org, ev.ID, TiersInput{
		Tiers:    []TierInput{{Name: "Standard", PricePaise: 50000, Color: "#123456"}},
		Sections: []SectionInput{{SectionID: f.pune.sections[1], Tier: "Standard"}},
	})
	require.NoError(t, err)
	require.Len(t, d.Tiers, 1)
	assert.Equal(t, "Standard", d.Tiers[0].Name)
	assert.Equal(t, []SectionTier{{SectionID: f.pune.sections[1], SectionName: "Balcony", TierID: d.Tiers[0].ID}}, d.SectionTiers)
	assert.Equal(t, int64(50000), *d.PriceFromPaise)
	assert.Equal(t, 1, queryInt(t, f.d, "SELECT count(*) FROM price_tiers WHERE event_id = $1", ev.ID))
	assert.Equal(t, 1, queryInt(t, f.d, "SELECT count(*) FROM event_section_tiers WHERE event_id = $1", ev.ID))
}

func TestSetTiers_Validation(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Checked"))
	gold := TierInput{Name: "Gold", PricePaise: 100, Color: "#000000"}

	tests := []struct {
		name   string
		in     TiersInput
		fields map[string]string
	}{
		{"section of another venue", TiersInput{
			Tiers:    []TierInput{gold},
			Sections: []SectionInput{{f.pune.sections[0], "Gold"}, {f.mumbai.sections[0], "Gold"}},
		}, map[string]string{"sections.1.section_id": "is not a section of this event's venue"}},
		{"unknown section", TiersInput{
			Tiers:    []TierInput{gold},
			Sections: []SectionInput{{uuid.New(), "Gold"}},
		}, map[string]string{"sections.0.section_id": "is not a section of this event's venue"}},
		{"duplicate tier names", TiersInput{
			Tiers:    []TierInput{gold, {Name: "gold", PricePaise: 5, Color: "#000000"}},
			Sections: []SectionInput{{f.pune.sections[0], "Gold"}},
		}, map[string]string{"tiers.1.name": "is the name of another tier"}},
		{"section twice and unknown tier", TiersInput{
			Tiers:    []TierInput{gold},
			Sections: []SectionInput{{f.pune.sections[0], "Gold"}, {f.pune.sections[0], "Bronze"}},
		}, map[string]string{"sections.1.section_id": "is listed more than once", "sections.1.tier": "does not name a tier in this request"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.svc.SetTiers(f.org, ev.ID, tt.in)
			assert.Equal(t, tt.fields, fieldErrors(t, err))
		})
	}
	assert.Equal(t, 0, queryInt(t, f.d, "SELECT count(*) FROM price_tiers"))
}

func TestSetTiers_OnlyOwnDrafts(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Owned"))

	_, err := f.svc.SetTiers(f.org2, ev.ID, goldSilver(f.pune))
	require.ErrorIs(t, err, apperr.ErrForbidden)
	_, err = f.svc.SetTiers(f.customer, ev.ID, goldSilver(f.pune))
	require.ErrorIs(t, err, apperr.ErrForbidden)
	_, err = f.svc.SetTiers(f.org, uuid.New(), goldSilver(f.pune))
	require.ErrorIs(t, err, apperr.ErrNotFound)

	_, err = f.svc.SetTiers(f.admin, ev.ID, goldSilver(f.pune))
	require.NoError(t, err, "admins may set tiers on any draft")

	publish(t, f.d, ev.ID)
	_, err = f.svc.SetTiers(f.org, ev.ID, goldSilver(f.pune))
	require.ErrorIs(t, err, ErrEventNotEditable)
}

// TestSetTiers_FailureKeepsTheOldTiers makes the insert fail after the old
// tiers were deleted (a color the schema would refuse, which only the
// database checks here): the whole replacement must roll back.
func TestSetTiers_FailureKeepsTheOldTiers(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Atomic"))
	before, err := f.svc.SetTiers(f.org, ev.ID, goldSilver(f.pune))
	require.NoError(t, err)

	bad := goldSilver(f.pune)
	bad.Tiers[1].Color = "red"
	_, err = f.svc.SetTiers(f.org, ev.ID, bad)
	assert.Equal(t, map[string]string{"tiers": "every color must look like #a1b2c3"}, fieldErrors(t, err))

	after, err := f.svc.GetOwn(f.org, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, before.Tiers, after.Tiers)
	assert.Equal(t, before.SectionTiers, after.SectionTiers)
}

// TestConcurrentSetTiers_ReadersSeeOldOrNewNeverAMix replaces the tiers over
// and over from two writers while readers load the event: every read must
// show one complete set.
func TestConcurrentSetTiers_ReadersSeeOldOrNewNeverAMix(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Swap"))
	setA := goldSilver(f.pune)
	setB := TiersInput{
		Tiers: []TierInput{
			{Name: "Front", PricePaise: 9000, Color: "#ff0000"},
			{Name: "Middle", PricePaise: 6000, Color: "#00ff00"},
			{Name: "Back", PricePaise: 3000, Color: "#0000ff"},
		},
		Sections: []SectionInput{{SectionID: f.pune.sections[0], Tier: "Back"}},
	}
	_, err := f.svc.SetTiers(f.org, ev.ID, setA)
	require.NoError(t, err)

	names := func(d Detail) []string {
		var out []string
		for _, tier := range d.Tiers {
			out = append(out, tier.Name)
		}
		return out
	}

	// Readers run as the organizer until the writers are done.
	ctx, stop := context.WithCancel(f.org)
	var wg sync.WaitGroup
	writeErrs := make(chan error, 100)
	for w := range 2 {
		wg.Go(func() {
			for i := range 15 {
				in := setA
				if (i+w)%2 == 0 {
					in = setB
				}
				if _, err := f.svc.SetTiers(f.org, ev.ID, in); err != nil {
					writeErrs <- err
				}
			}
		})
	}
	var reads sync.WaitGroup
	readErrs := make(chan string, 1000)
	for range 3 {
		reads.Go(func() {
			for ctx.Err() == nil {
				d, err := f.svc.GetOwn(ctx, ev.ID)
				if ctx.Err() != nil {
					return // cancelled mid-read: the writers are done
				}
				if err != nil {
					readErrs <- err.Error()
					return
				}
				got := names(d)
				tierIDs := map[uuid.UUID]bool{}
				for _, tier := range d.Tiers {
					tierIDs[tier.ID] = true
				}
				switch {
				case slices.Equal(got, []string{"Gold", "Silver"}) && len(d.SectionTiers) == 2:
				case slices.Equal(got, []string{"Front", "Middle", "Back"}) && len(d.SectionTiers) == 1:
				default:
					readErrs <- fmt.Sprintf("mixed state: tiers %v, %d mapped sections", got, len(d.SectionTiers))
				}
				for _, st := range d.SectionTiers {
					if !tierIDs[st.TierID] {
						readErrs <- "a section maps to a tier that is not in the list"
					}
				}
			}
		})
	}
	wg.Wait()
	stop()
	reads.Wait()
	close(writeErrs)
	close(readErrs)

	for err := range writeErrs {
		t.Errorf("writer: %v", err)
	}
	for msg := range readErrs {
		t.Error(msg)
	}
	assert.LessOrEqual(t, queryInt(t, f.d, "SELECT count(*) FROM price_tiers WHERE event_id = $1", ev.ID), 3)
}

// ---------- read ----------

func TestGet_PublicSeesPublishedAndCancelledOnly(t *testing.T) {
	f := newFixture(t)
	draft := f.create(t, f.org, newEvent(f.pune.id, "Draft"))
	live := f.create(t, f.org, newEvent(f.pune.id, "Live"))
	gone := f.create(t, f.org, newEvent(f.pune.id, "Gone"))
	publish(t, f.d, live.ID)
	cancel(t, f.d, gone.ID)

	_, err := f.svc.Get(context.Background(), draft.ID)
	require.ErrorIs(t, err, apperr.ErrNotFound)
	_, err = f.svc.Get(context.Background(), uuid.New())
	require.ErrorIs(t, err, apperr.ErrNotFound)

	d, err := f.svc.Get(context.Background(), live.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusPublished, d.Status)
	assert.Equal(t, SaleUpcoming, d.SaleState)
	assert.Equal(t, ptr(4), d.SeatTotal)
	assert.NotNil(t, d.PublishedAt)

	d, err = f.svc.Get(context.Background(), gone.ID)
	require.NoError(t, err)
	assert.Equal(t, SaleCancelled, d.SaleState)
	assert.NotNil(t, d.CancelledAt)
}

func TestGetOwn_Access(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Private draft"))

	d, err := f.svc.GetOwn(f.org, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, SaleDraft, d.SaleState)

	_, err = f.svc.GetOwn(f.admin, ev.ID)
	require.NoError(t, err)

	_, err = f.svc.GetOwn(f.org2, ev.ID)
	require.ErrorIs(t, err, apperr.ErrForbidden)
	_, err = f.svc.GetOwn(f.customer, ev.ID)
	require.ErrorIs(t, err, apperr.ErrForbidden)
	_, err = f.svc.GetOwn(f.org, uuid.New())
	require.ErrorIs(t, err, apperr.ErrNotFound)
}

func TestSaleState_FromTheDatabaseClockAndSeatAvailability(t *testing.T) {
	f := newFixture(t)
	in := newEvent(f.pune.id, "On sale now")
	in.SaleOpensAt = time.Now().Add(-time.Hour) // the sale may already be open
	onSale := f.create(t, f.org, in)
	soldOut := f.create(t, f.org, in)
	upcoming := f.create(t, f.org, newEvent(f.pune.id, "Later"))
	lobby := newEvent(f.pune.id, "Lobby")
	lobby.HighDemand = ptr(true)
	lobby.SaleOpensAt = time.Now().Add(10 * time.Minute)
	inLobby := f.create(t, f.org, lobby)
	for _, id := range []uuid.UUID{onSale.ID, soldOut.ID, upcoming.ID, inLobby.ID} {
		publish(t, f.d, id)
	}
	f.seats.soldOut[soldOut.ID] = true

	want := map[uuid.UUID]SaleState{onSale.ID: SaleOnSale, soldOut.ID: SaleSoldOut, upcoming.ID: SaleUpcoming, inLobby.ID: SaleLobby}
	for id, state := range want {
		d, err := f.svc.Get(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, state, d.SaleState, d.Title)
	}

	f.seats.asked = nil
	page, err := f.svc.Search(context.Background(), SearchFilter{})
	require.NoError(t, err)
	require.Len(t, page.Items, 4)
	for _, it := range page.Items {
		assert.Equal(t, want[it.ID], it.SaleState, it.Title)
	}
	assert.ElementsMatch(t, []uuid.UUID{onSale.ID, soldOut.ID}, f.seats.asked, "only events whose sale is open are looked up")

	// The sale closes when the event starts, by the database clock.
	exec(t, f.d, "UPDATE events SET starts_at = now() - interval '1 second' WHERE id = $1", onSale.ID)
	d, err := f.svc.Get(context.Background(), onSale.ID)
	require.NoError(t, err)
	assert.Equal(t, SaleClosed, d.SaleState)
}

func TestSaleState_WithoutSeatAvailabilityNothingIsSoldOut(t *testing.T) {
	f := newFixture(t)
	svc := NewService(f.d, nil, logging.Discard())
	in := newEvent(f.pune.id, "Open")
	in.SaleOpensAt = time.Now().Add(-time.Hour)
	ev := f.create(t, f.org, in)
	publish(t, f.d, ev.ID)

	d, err := svc.Get(context.Background(), ev.ID)
	require.NoError(t, err)
	assert.Equal(t, SaleOnSale, d.SaleState)
}

// ---------- lists ----------

func TestSearch_Filters(t *testing.T) {
	f := newFixture(t)
	day := 24 * time.Hour
	base := time.Now().UTC().Truncate(time.Microsecond).Add(10 * day)
	mk := func(venue uuid.UUID, title, category string, startsIn time.Duration) uuid.UUID {
		in := newEvent(venue, title)
		in.Category = category
		in.StartsAt = base.Add(startsIn)
		in.SaleOpensAt = in.StartsAt.Add(-5 * day)
		ev := f.create(t, f.org, in)
		publish(t, f.d, ev.ID)
		return ev.ID
	}
	rock := mk(f.pune.id, "Rock Night", "music", 0)
	jazz := mk(f.pune.id, "Jazz Evening", "music", 2*day)
	cricket := mk(f.mumbai.id, "Cricket Final", "sports", day)
	percent := mk(f.mumbai.id, "100% Comedy", "comedy", 3*day)
	underscore := mk(f.mumbai.id, "snake_case talk", "conference", 4*day)
	plain := mk(f.mumbai.id, "snakeXcase talk", "conference", 5*day)
	cancelled := mk(f.pune.id, "Cancelled Rock", "music", 6*day)
	cancel(t, f.d, cancelled)

	// Not listed: a draft, and a published event that already started.
	f.create(t, f.org, newEvent(f.pune.id, "Draft Rock"))
	started := mk(f.pune.id, "Started Rock", "music", 7*day)
	exec(t, f.d, "UPDATE events SET starts_at = now() - interval '1 hour', sale_opens_at = now() - interval '2 days' WHERE id = $1", started)

	ids := func(filter SearchFilter) []uuid.UUID {
		t.Helper()
		page, err := f.svc.Search(context.Background(), filter)
		require.NoError(t, err)
		out := []uuid.UUID{}
		for _, it := range page.Items {
			out = append(out, it.ID)
		}
		return out
	}
	from, to := base.Add(day), base.Add(3*day)

	tests := []struct {
		name   string
		filter SearchFilter
		want   []uuid.UUID
	}{
		{"everything, soonest first", SearchFilter{}, []uuid.UUID{rock, cricket, jazz, percent, underscore, plain, cancelled}},
		{"city ignores case", SearchFilter{City: ptr("pUNE")}, []uuid.UUID{rock, jazz, cancelled}},
		{"city is an exact match", SearchFilter{City: ptr("Pun")}, []uuid.UUID{}},
		{"category", SearchFilter{Category: ptr("sports")}, []uuid.UUID{cricket}},
		{"from is inclusive, to exclusive", SearchFilter{From: &from, To: &to}, []uuid.UUID{cricket, jazz}},
		{"q is a case-insensitive substring", SearchFilter{Query: ptr("ROCK")}, []uuid.UUID{rock, cancelled}},
		{"q matches % literally", SearchFilter{Query: ptr("100%")}, []uuid.UUID{percent}},
		{"q matches _ literally", SearchFilter{Query: ptr("snake_")}, []uuid.UUID{underscore}},
		{"blank q is no filter", SearchFilter{Query: ptr("  "), Category: ptr("conference")}, []uuid.UUID{underscore, plain}},
		{"filters combine", SearchFilter{City: ptr("pune"), Category: ptr("music"), Query: ptr("jazz")}, []uuid.UUID{jazz}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ids(tt.filter))
		})
	}
}

func TestSearch_SummaryFields(t *testing.T) {
	f := newFixture(t)
	ev := f.create(t, f.org, newEvent(f.pune.id, "Priced"))
	bare := f.create(t, f.org, newEvent(f.mumbai.id, "Unpriced"))
	_, err := f.svc.SetTiers(f.org, ev.ID, goldSilver(f.pune))
	require.NoError(t, err)
	publish(t, f.d, ev.ID)
	publish(t, f.d, bare.ID)

	page, err := f.svc.Search(context.Background(), SearchFilter{})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	byID := map[uuid.UUID]Summary{}
	for _, it := range page.Items {
		byID[it.ID] = it
	}
	priced := byID[ev.ID]
	require.NotNil(t, priced.PriceFromPaise)
	assert.Equal(t, int64(100000), *priced.PriceFromPaise)
	assert.Equal(t, Venue{ID: f.pune.id, Name: "Demo Arena", City: "Pune"}, priced.Venue)
	assert.Equal(t, StatusPublished, priced.Status)
	assert.Nil(t, byID[bare.ID].PriceFromPaise, "no tiers: no price")
}

func TestSearch_PagesThroughEveryEventOnce(t *testing.T) {
	f := newFixture(t)
	// Groups of events with the same start time: the id breaks the tie, so
	// a page boundary inside a group neither skips nor repeats.
	starts := time.Now().UTC().Truncate(time.Microsecond).Add(20 * 24 * time.Hour)
	var want []uuid.UUID
	for i := range 7 {
		in := newEvent(f.pune.id, fmt.Sprintf("Event %d", i))
		in.StartsAt = starts.Add(time.Duration(i/3) * time.Hour)
		ev := f.create(t, f.org, in)
		publish(t, f.d, ev.ID)
		want = append(want, ev.ID)
	}
	// ids are uuidv7, increasing in creation order, which here is also the
	// (starts_at, id) order.

	var got []uuid.UUID
	var sizes []int
	cur := ""
	for range 10 {
		page, err := f.svc.Search(context.Background(), SearchFilter{Limit: 3, Cursor: cur})
		require.NoError(t, err)
		sizes = append(sizes, len(page.Items))
		for _, it := range page.Items {
			got = append(got, it.ID)
		}
		if page.NextCursor == "" {
			break
		}
		cur = page.NextCursor
	}
	assert.Equal(t, []int{3, 3, 1}, sizes)
	assert.Equal(t, want, got)

	// Exactly a full last page: no empty page after it.
	page, err := f.svc.Search(context.Background(), SearchFilter{Limit: 7})
	require.NoError(t, err)
	assert.Len(t, page.Items, 7)
	assert.Empty(t, page.NextCursor)
}

func TestSearch_RejectsBadCursors(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Search(context.Background(), SearchFilter{Cursor: "garbage"})
	assert.Equal(t, map[string]string{"query.cursor": "is not a valid cursor for this list"}, fieldErrors(t, err))

	_, err = f.svc.Search(context.Background(), SearchFilter{Cursor: encodeCursor(cursorOrg, time.Now(), uuid.New())})
	require.ErrorIs(t, err, ErrInvalidCursor)

	_, err = f.svc.ListOwn(f.org, encodeCursor(cursorPublic, time.Now(), uuid.New()), 0)
	require.ErrorIs(t, err, ErrInvalidCursor)
}

func TestListOwn_OrganizersSeeTheirsAdminsSeeAll(t *testing.T) {
	f := newFixture(t)
	var mine []uuid.UUID
	for i := range 5 {
		mine = append(mine, f.create(t, f.org, newEvent(f.pune.id, fmt.Sprintf("Mine %d", i))).ID)
	}
	publish(t, f.d, mine[1])
	theirs := f.create(t, f.org2, newEvent(f.mumbai.id, "Theirs")).ID
	slices.Reverse(mine) // newest first

	collect := func(ctx context.Context, limit int) ([]uuid.UUID, []int) {
		t.Helper()
		var ids []uuid.UUID
		var sizes []int
		cur := ""
		for range 10 {
			page, err := f.svc.ListOwn(ctx, cur, limit)
			require.NoError(t, err)
			sizes = append(sizes, len(page.Items))
			for _, it := range page.Items {
				ids = append(ids, it.ID)
			}
			if page.NextCursor == "" {
				break
			}
			cur = page.NextCursor
		}
		return ids, sizes
	}

	ids, sizes := collect(f.org, 2)
	assert.Equal(t, mine, ids, "drafts included, newest first, own events only")
	assert.Equal(t, []int{2, 2, 1}, sizes)

	ids, _ = collect(f.org2, 0)
	assert.Equal(t, []uuid.UUID{theirs}, ids)

	ids, _ = collect(f.admin, 4)
	assert.Equal(t, append([]uuid.UUID{theirs}, mine...), ids)

	_, err := f.svc.ListOwn(f.customer, "", 0)
	require.ErrorIs(t, err, apperr.ErrForbidden)
}

func TestListOwn_ShowsSaleStates(t *testing.T) {
	f := newFixture(t)
	draft := f.create(t, f.org, newEvent(f.pune.id, "Draft")).ID
	live := f.create(t, f.org, newEvent(f.pune.id, "Live")).ID
	publish(t, f.d, live)

	page, err := f.svc.ListOwn(f.org, "", 0)
	require.NoError(t, err)
	states := map[uuid.UUID]SaleState{}
	for _, it := range page.Items {
		states[it.ID] = it.SaleState
	}
	assert.Equal(t, map[uuid.UUID]SaleState{draft: SaleDraft, live: SaleUpcoming}, states)
}
