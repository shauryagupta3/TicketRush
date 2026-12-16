package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// API tests of the events module. Venues are inserted with SQL (the venues
// module is built in parallel); publishing is simulated with SQL until step 09.

type eventsAPI struct {
	base, dbURL string
	org, org2   *client
	admin       *client
	customer    *client
	anon        *client

	venueID      uuid.UUID
	sections     []uuid.UUID // Floor, Balcony
	otherVenueID uuid.UUID
}

func startEventsAPI(t *testing.T) *eventsAPI {
	t.Helper()
	base, _, _, dbURL := startAPIWithDB(t)
	a := &eventsAPI{
		base:     base + "/api/v1",
		dbURL:    dbURL,
		org:      loggedInClient(t, base, dbURL, "org@example.com", "organizer"),
		org2:     loggedInClient(t, base, dbURL, "org2@example.com", "organizer"),
		admin:    loggedInClient(t, base, dbURL, "admin@example.com", "admin"),
		customer: loggedInClient(t, base, dbURL, "customer@example.com", "customer"),
		anon:     newClient(t),
	}
	a.venueID, a.sections = insertTestVenue(t, dbURL, "Demo Arena", "Pune", "Floor", "Balcony")
	a.otherVenueID, _ = insertTestVenue(t, dbURL, "Sea Lawn", "Mumbai", "Lawn")
	return a
}

// insertTestVenue creates a venue (owned by the admin) with one seat per section.
func insertTestVenue(t *testing.T, dbURL, name, city string, sections ...string) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	venueID := uuid.New()
	execSQL(t, dbURL, `INSERT INTO venues (id, name, city, created_by, seat_count, width, height)
		VALUES ($1, $2, $3, (SELECT id FROM users WHERE email = 'admin@example.com'), $4, 100, 100)`,
		venueID, name, city, len(sections))
	ids := make([]uuid.UUID, len(sections))
	for i, s := range sections {
		ids[i] = uuid.New()
		execSQL(t, dbURL, "INSERT INTO venue_sections (id, venue_id, name, sort_order) VALUES ($1, $2, $3, $4)", ids[i], venueID, s, i)
		execSQL(t, dbURL, "INSERT INTO venue_seats (venue_id, section_id, seat_idx, row_label, seat_number, x, y) VALUES ($1, $2, $3, 'A', 1, $3, 0)", venueID, ids[i], i)
	}
	return venueID, ids
}

// publishEvent does what publishing (step 09) will do to the events row.
func (a *eventsAPI) publishEvent(t *testing.T, id uuid.UUID) {
	t.Helper()
	execSQL(t, a.dbURL, "UPDATE events SET status = 'PUBLISHED', published_at = now(), seat_total = 2 WHERE id = $1", id)
}

func (a *eventsAPI) eventBody(title string, startsIn time.Duration) map[string]any {
	starts := time.Now().UTC().Add(startsIn).Truncate(time.Second)
	return map[string]any{
		"venue_id":      a.venueID,
		"title":         title,
		"category":      "music",
		"starts_at":     starts,
		"sale_opens_at": starts.Add(-7 * 24 * time.Hour),
	}
}

func (a *eventsAPI) createEvent(t *testing.T, c *client, body map[string]any) apigen.EventDetail {
	t.Helper()
	res := c.do(t, http.MethodPost, a.base+"/org/events", body)
	require.Equal(t, http.StatusCreated, res.status, string(res.body))
	return decodeDetail(t, res)
}

func decodeDetail(t *testing.T, res response) apigen.EventDetail {
	t.Helper()
	var d apigen.EventDetail
	require.NoError(t, json.Unmarshal(res.body, &d), string(res.body))
	return d
}

func decodePage(t *testing.T, res response) apigen.EventPage {
	t.Helper()
	var p apigen.EventPage
	require.NoError(t, json.Unmarshal(res.body, &p), string(res.body))
	return p
}

// errorFields returns error.details.fields of an error response.
func errorFields(t *testing.T, res response) map[string]string {
	t.Helper()
	var body struct {
		Error struct {
			Details struct {
				Fields map[string]string `json:"fields"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.body, &body), string(res.body))
	return body.Error.Details.Fields
}

func eventURL(base string, id uuid.UUID, suffix string) string {
	return base + "/org/events/" + id.String() + suffix
}

func TestEventsAPI_CreateSetTiersPublishAndRead(t *testing.T) {
	a := startEventsAPI(t)

	// Create a draft.
	ev := a.createEvent(t, a.org, a.eventBody("Rock Night", 30*24*time.Hour))
	assert.Equal(t, apigen.EventStatusDRAFT, ev.Status)
	assert.Equal(t, apigen.SaleStateDRAFT, ev.SaleState)
	assert.Equal(t, 20, ev.AdmissionRate)
	assert.Equal(t, 1000, ev.AdmissionCap)
	assert.Equal(t, apigen.EventVenue{Id: a.venueID, Name: "Demo Arena", City: "Pune"}, ev.Venue)
	assert.Empty(t, ev.Tiers)
	assert.Nil(t, ev.PriceFromPaise)

	// Set tiers.
	res := a.org.do(t, http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), map[string]any{
		"tiers": []map[string]any{
			{"name": "Gold", "price_paise": 250000, "color": "#d4a017"},
			{"name": "Silver", "price_paise": 100000, "color": "#c0c0c0"},
		},
		"sections": []map[string]any{
			{"section_id": a.sections[0], "tier": "Gold"},
			{"section_id": a.sections[1], "tier": "Silver"},
		},
	})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	ev = decodeDetail(t, res)
	require.Len(t, ev.Tiers, 2)
	require.Len(t, ev.SectionTiers, 2)
	assert.Equal(t, "Floor", ev.SectionTiers[0].SectionName)
	assert.Equal(t, ev.Tiers[0].Id, ev.SectionTiers[0].TierId)
	require.NotNil(t, ev.PriceFromPaise)
	assert.Equal(t, int64(100000), *ev.PriceFromPaise)

	// The owner sees the draft; the public does not.
	res = a.org.do(t, http.MethodGet, eventURL(a.base, ev.Id, ""), nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	res = a.anon.do(t, http.MethodGet, a.base+"/events/"+ev.Id.String(), nil)
	assert.Equal(t, http.StatusNotFound, res.status)
	assert.Equal(t, "NOT_FOUND", errorCode(t, res))

	// Published: public, and only the admission settings can change.
	a.publishEvent(t, ev.Id)
	res = a.anon.do(t, http.MethodGet, a.base+"/events/"+ev.Id.String(), nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	pub := decodeDetail(t, res)
	assert.Equal(t, apigen.SaleStateUPCOMING, pub.SaleState)
	assert.Equal(t, 2, *pub.SeatTotal)
	assert.WithinDuration(t, time.Now(), pub.ServerTime, time.Minute)

	res = a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{"title": "Renamed"})
	assert.Equal(t, http.StatusUnprocessableEntity, res.status)
	assert.Equal(t, "EVENT_NOT_EDITABLE", errorCode(t, res))

	res = a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{"admission_rate": 40, "admission_cap": 500})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	upd := decodeDetail(t, res)
	assert.Equal(t, 40, upd.AdmissionRate)
	assert.Equal(t, 500, upd.AdmissionCap)

	res = a.org.do(t, http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), map[string]any{
		"tiers":    []map[string]any{{"name": "Gold", "price_paise": 1, "color": "#000000"}},
		"sections": []map[string]any{{"section_id": a.sections[0], "tier": "Gold"}},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, res.status)
	assert.Equal(t, "EVENT_NOT_EDITABLE", errorCode(t, res))
}

func TestEventsAPI_DraftEdits(t *testing.T) {
	a := startEventsAPI(t)
	ev := a.createEvent(t, a.org, a.eventBody("Draft", 30*24*time.Hour))

	res := a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{
		"title": "Better title", "category": "comedy", "high_demand": true,
	})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	d := decodeDetail(t, res)
	assert.Equal(t, "Better title", d.Title)
	assert.Equal(t, apigen.Comedy, d.Category)
	assert.True(t, d.HighDemand)

	res = a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{"sale_opens_at": ev.StartsAt.Add(time.Hour)})
	assert.Equal(t, http.StatusBadRequest, res.status)
	assert.Equal(t, map[string]string{"sale_opens_at": "must be before starts_at"}, errorFields(t, res))

	res = a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{})
	assert.Equal(t, http.StatusBadRequest, res.status, "an empty change is refused by the schema")

	res = a.org.do(t, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{"venue_id": a.otherVenueID})
	assert.Equal(t, http.StatusBadRequest, res.status, "the venue cannot change")
	assert.Contains(t, errorFields(t, res), "venue_id")
}

func TestEventsAPI_Access(t *testing.T) {
	a := startEventsAPI(t)
	ev := a.createEvent(t, a.org, a.eventBody("Mine", 30*24*time.Hour))
	tiers := map[string]any{
		"tiers":    []map[string]any{{"name": "Gold", "price_paise": 100, "color": "#000000"}},
		"sections": []map[string]any{{"section_id": a.sections[0], "tier": "Gold"}},
	}

	tests := []struct {
		name   string
		c      *client
		method string
		url    string
		body   any
		status int
		code   string
	}{
		{"anonymous create", a.anon, http.MethodPost, a.base + "/org/events", a.eventBody("x", 24*time.Hour), 401, "UNAUTHENTICATED"},
		{"customer create", a.customer, http.MethodPost, a.base + "/org/events", a.eventBody("x", 24*time.Hour), 403, "FORBIDDEN"},
		{"customer list", a.customer, http.MethodGet, a.base + "/org/events", nil, 403, "FORBIDDEN"},
		{"customer get", a.customer, http.MethodGet, eventURL(a.base, ev.Id, ""), nil, 403, "FORBIDDEN"},
		{"other organizer get", a.org2, http.MethodGet, eventURL(a.base, ev.Id, ""), nil, 403, "FORBIDDEN"},
		{"other organizer update", a.org2, http.MethodPatch, eventURL(a.base, ev.Id, ""), map[string]any{"title": "Mine now"}, 403, "FORBIDDEN"},
		{"other organizer tiers", a.org2, http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiers, 403, "FORBIDDEN"},
		{"unknown event", a.org, http.MethodGet, eventURL(a.base, uuid.New(), ""), nil, 404, "NOT_FOUND"},
		{"unknown event update", a.org, http.MethodPatch, eventURL(a.base, uuid.New(), ""), map[string]any{"title": "x"}, 404, "NOT_FOUND"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := tt.c.do(t, tt.method, tt.url, tt.body)
			assert.Equal(t, tt.status, res.status, string(res.body))
			assert.Equal(t, tt.code, errorCode(t, res))
		})
	}

	t.Run("admin may read and change any event", func(t *testing.T) {
		res := a.admin.do(t, http.MethodGet, eventURL(a.base, ev.Id, ""), nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		res = a.admin.do(t, http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiers)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
	})

	t.Run("nothing was changed by refused requests", func(t *testing.T) {
		res := a.org.do(t, http.MethodGet, eventURL(a.base, ev.Id, ""), nil)
		require.Equal(t, http.StatusOK, res.status)
		assert.Equal(t, "Mine", decodeDetail(t, res).Title)
	})
}

func TestEventsAPI_ValidationErrors(t *testing.T) {
	a := startEventsAPI(t)
	ev := a.createEvent(t, a.org, a.eventBody("Valid", 30*24*time.Hour))

	createWith := func(edit func(map[string]any)) map[string]any {
		b := a.eventBody("Valid", 30*24*time.Hour)
		edit(b)
		return b
	}
	tiersWith := func(tiers []map[string]any, sections []map[string]any) map[string]any {
		return map[string]any{"tiers": tiers, "sections": sections}
	}
	gold := map[string]any{"name": "Gold", "price_paise": 100, "color": "#000000"}

	tests := []struct {
		name   string
		method string
		url    string
		body   any
		field  string
	}{
		{"unknown venue", http.MethodPost, a.base + "/org/events", createWith(func(b map[string]any) { b["venue_id"] = uuid.New() }), "venue_id"},
		{"start in the past", http.MethodPost, a.base + "/org/events", createWith(func(b map[string]any) {
			b["starts_at"] = time.Now().Add(-time.Hour)
			b["sale_opens_at"] = time.Now().Add(-2 * time.Hour)
		}), "starts_at"},
		{"sale after start", http.MethodPost, a.base + "/org/events", createWith(func(b map[string]any) { b["sale_opens_at"] = time.Now().Add(60 * 24 * time.Hour) }), "sale_opens_at"},
		{"missing title (schema)", http.MethodPost, a.base + "/org/events", createWith(func(b map[string]any) { delete(b, "title") }), "title"},
		{"unknown category (schema)", http.MethodPost, a.base + "/org/events", createWith(func(b map[string]any) { b["category"] = "opera" }), "category"},
		{"duplicate tier name", http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiersWith(
			[]map[string]any{gold, {"name": "GOLD", "price_paise": 5, "color": "#111111"}},
			[]map[string]any{{"section_id": a.sections[0], "tier": "Gold"}}), "tiers.1.name"},
		{"section of another venue", http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiersWith(
			[]map[string]any{gold},
			[]map[string]any{{"section_id": a.sections[0], "tier": "Gold"}, {"section_id": uuid.New(), "tier": "Gold"}}), "sections.1.section_id"},
		{"unknown tier", http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiersWith(
			[]map[string]any{gold},
			[]map[string]any{{"section_id": a.sections[0], "tier": "Bronze"}}), "sections.0.tier"},
		{"bad color (schema)", http.MethodPut, eventURL(a.base, ev.Id, "/tiers"), tiersWith(
			[]map[string]any{{"name": "Gold", "price_paise": 100, "color": "gold"}},
			[]map[string]any{{"section_id": a.sections[0], "tier": "Gold"}}), "tiers.0.color"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := a.org.do(t, tt.method, tt.url, tt.body)
			assert.Equal(t, http.StatusBadRequest, res.status, string(res.body))
			assert.Equal(t, "VALIDATION_FAILED", errorCode(t, res))
			assert.Contains(t, errorFields(t, res), tt.field)
		})
	}
}

func TestEventsAPI_ListFiltersAndPaging(t *testing.T) {
	a := startEventsAPI(t)
	day := 24 * time.Hour

	var pune []uuid.UUID
	for i, title := range []string{"Rock One", "Rock Two", "Jazz Three", "Rock Four"} {
		ev := a.createEvent(t, a.org, a.eventBody(title, time.Duration(10+i)*day))
		a.publishEvent(t, ev.Id)
		pune = append(pune, ev.Id)
	}
	mumbai := a.eventBody("Rock by the Sea", 12*day+time.Hour)
	mumbai["venue_id"] = a.otherVenueID
	mumbai["category"] = "sports"
	sea := a.createEvent(t, a.org2, mumbai)
	a.publishEvent(t, sea.Id)
	draft := a.createEvent(t, a.org, a.eventBody("Rock Draft", 11*day))

	list := func(t *testing.T, query url.Values) apigen.EventPage {
		t.Helper()
		res := a.anon.do(t, http.MethodGet, a.base+"/events?"+query.Encode(), nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		return decodePage(t, res)
	}
	ids := func(p apigen.EventPage) []uuid.UUID {
		out := []uuid.UUID{}
		for _, it := range p.Items {
			out = append(out, it.Id)
		}
		return out
	}

	t.Run("everything published, soonest first, drafts hidden", func(t *testing.T) {
		p := list(t, url.Values{})
		assert.Equal(t, []uuid.UUID{pune[0], pune[1], pune[2], sea.Id, pune[3]}, ids(p))
		assert.NotContains(t, ids(p), draft.Id)
		assert.Nil(t, p.NextCursor)
	})

	t.Run("filters", func(t *testing.T) {
		assert.Equal(t, []uuid.UUID{sea.Id}, ids(list(t, url.Values{"city": {"MUMBAI"}})))
		assert.Equal(t, []uuid.UUID{sea.Id}, ids(list(t, url.Values{"category": {"sports"}})))
		assert.Equal(t, []uuid.UUID{pune[0], pune[1], sea.Id, pune[3]}, ids(list(t, url.Values{"q": {"rock"}})))
		// Half a day away from every start time, so a slow test run cannot
		// move a bound across an event.
		from := time.Now().Add(10*day + day/2).Format(time.RFC3339)
		to := time.Now().Add(12*day + day/2).Format(time.RFC3339)
		assert.Equal(t, []uuid.UUID{pune[1], pune[2], sea.Id}, ids(list(t, url.Values{"from": {from}, "to": {to}})))
		assert.Equal(t, []uuid.UUID{pune[0], pune[1], pune[3]}, ids(list(t, url.Values{"q": {"rock"}, "city": {"pune"}})))
	})

	t.Run("paging", func(t *testing.T) {
		var got []uuid.UUID
		query := url.Values{"limit": {"2"}}
		for range 5 {
			p := list(t, query)
			got = append(got, ids(p)...)
			if p.NextCursor == nil {
				break
			}
			query.Set("cursor", *p.NextCursor)
		}
		assert.Equal(t, []uuid.UUID{pune[0], pune[1], pune[2], sea.Id, pune[3]}, got)
	})

	t.Run("bad parameters", func(t *testing.T) {
		res := a.anon.do(t, http.MethodGet, a.base+"/events?cursor=not-a-cursor", nil)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, map[string]string{"query.cursor": "is not a valid cursor for this list"}, errorFields(t, res))

		res = a.anon.do(t, http.MethodGet, a.base+"/events?limit=51", nil)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Contains(t, errorFields(t, res), "query.limit")
	})

	t.Run("organizer list: own events with drafts, newest first", func(t *testing.T) {
		res := a.org.do(t, http.MethodGet, a.base+"/org/events?limit=3", nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		p := decodePage(t, res)
		assert.Equal(t, []uuid.UUID{draft.Id, pune[3], pune[2]}, ids(p))
		assert.Equal(t, apigen.SaleStateDRAFT, p.Items[0].SaleState)
		require.NotNil(t, p.NextCursor)

		res = a.org.do(t, http.MethodGet, a.base+"/org/events?limit=3&cursor="+url.QueryEscape(*p.NextCursor), nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		p = decodePage(t, res)
		assert.Equal(t, []uuid.UUID{pune[1], pune[0]}, ids(p))
		assert.Nil(t, p.NextCursor)

		res = a.admin.do(t, http.MethodGet, a.base+"/org/events", nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		assert.Len(t, decodePage(t, res).Items, 6, "admins see every organizer's events")
	})
}
