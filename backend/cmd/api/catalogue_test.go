package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// TestCatalogue_FromVenueImportToSeatStatus walks the whole Phase 2 flow
// through the public API only, the way the frontend and an organizer use
// it: import a venue, create an event on it, price its sections, publish,
// then read what the seat map page reads. It proves the modules are wired
// together (venues -> events -> publish -> inventory), which each module's
// own tests, using SQL fixtures, cannot.
func TestCatalogue_FromVenueImportToSeatStatus(t *testing.T) {
	root, _, _, dbURL := startAPIWithDB(t)
	base := root + "/api/v1"
	org := loggedInClient(t, root, dbURL, "org@example.com", "organizer")
	anon := newClient(t)

	// Import a venue: 2 sections x 3 rows x 4 seats.
	res := org.do(t, http.MethodPost, base+"/org/venues", venueBody("Flow Hall", 2, 3, 4))
	require.Equal(t, http.StatusCreated, res.status, string(res.body))
	venue := decode[apigen.Venue](t, res)
	require.Len(t, venue.Sections, 2)
	assert.Equal(t, 24, venue.SeatCount)

	// Create an event whose sale is already open.
	starts := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)
	res = org.do(t, http.MethodPost, base+"/org/events", map[string]any{
		"venue_id":      venue.Id,
		"title":         "Flow Night",
		"category":      "music",
		"starts_at":     starts,
		"sale_opens_at": time.Now().UTC().Add(-time.Hour).Truncate(time.Second),
	})
	require.Equal(t, http.StatusCreated, res.status, string(res.body))
	ev := decode[apigen.EventDetail](t, res)

	// Publishing before pricing every section names the missing ones.
	res = org.do(t, http.MethodPut, eventURL(base, ev.Id, "/tiers"), map[string]any{
		"tiers":    []map[string]any{{"name": "Gold", "price_paise": 250000, "color": "#d4a017"}},
		"sections": []map[string]any{{"section_id": venue.Sections[0].Id, "tier": "Gold"}},
	})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	res = org.do(t, http.MethodPost, eventURL(base, ev.Id, "/publish"), nil)
	require.Equal(t, http.StatusUnprocessableEntity, res.status, string(res.body))
	assert.Equal(t, "EVENT_NOT_PUBLISHABLE", errorCode(t, res))

	// Price both sections and publish.
	res = org.do(t, http.MethodPut, eventURL(base, ev.Id, "/tiers"), map[string]any{
		"tiers": []map[string]any{
			{"name": "Gold", "price_paise": 250000, "color": "#d4a017"},
			{"name": "Silver", "price_paise": 100000, "color": "#c0c0c0"},
		},
		"sections": []map[string]any{
			{"section_id": venue.Sections[0].Id, "tier": "Gold"},
			{"section_id": venue.Sections[1].Id, "tier": "Silver"},
		},
	})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	res = org.do(t, http.MethodPost, eventURL(base, ev.Id, "/publish"), nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	pub := decode[apigen.EventDetail](t, res)
	assert.Equal(t, apigen.EventStatusPUBLISHED, pub.Status)
	assert.Equal(t, apigen.SaleStateONSALE, pub.SaleState)
	require.NotNil(t, pub.SeatTotal)
	assert.Equal(t, 24, *pub.SeatTotal)
	assert.Len(t, pub.SectionTiers, 2)

	// The public list shows it, on sale.
	res = anon.do(t, http.MethodGet, base+"/events?q=flow", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	page := decode[apigen.EventPage](t, res)
	require.Len(t, page.Items, 1)
	assert.Equal(t, apigen.SaleStateONSALE, page.Items[0].SaleState)

	// What the seat map page loads: seat map, then layout and status.
	res = anon.do(t, http.MethodGet, base+"/events/"+ev.Id.String()+"/seatmap", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	seatMap := decode[apigen.EventSeatMap](t, res)
	assert.Equal(t, venue.Id, seatMap.VenueId)
	require.Len(t, seatMap.Tiers, 2)
	require.Len(t, seatMap.SeatTier, 24)
	// Section 1 holds seats 0-11 (Gold, tier 0), section 2 seats 12-23.
	assert.Equal(t, 0, seatMap.SeatTier[0])
	assert.Equal(t, 1, seatMap.SeatTier[23])

	res = anon.do(t, http.MethodGet, base+"/venues/"+venue.Id.String()+"/layout", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	layout := decode[apigen.VenueLayout](t, res)
	assert.Len(t, layout.SeatX, 24)
	assert.Equal(t, []string{"Section 1", "Section 2"}, layout.Sections)

	res = anon.do(t, http.MethodGet, base+"/events/"+ev.Id.String()+"/seats/status", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	status := decode[apigen.SeatStatus](t, res)
	assert.Equal(t, "AAAAAAAAAAAAAAAAAAAAAAAA", status.Status)
	assert.Len(t, status.Versions, 24)

	// Selling every seat (orders arrive in step 13; SQL stands in) makes
	// the event SOLD_OUT in the list and the detail: inventory reports it
	// to the events module.
	execSQL(t, dbURL, "UPDATE event_seats SET status = 'SOLD', version = version + 1 WHERE event_id = $1", ev.Id)
	res = anon.do(t, http.MethodGet, base+"/events/"+ev.Id.String(), nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	assert.Equal(t, apigen.SaleStateSOLDOUT, decode[apigen.EventDetail](t, res).SaleState)
	res = anon.do(t, http.MethodGet, base+"/events?q=flow", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	assert.Equal(t, apigen.SaleStateSOLDOUT, decode[apigen.EventPage](t, res).Items[0].SaleState)
}
