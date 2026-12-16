package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// venueBody is an import request: sections side by side, each rows x perRow
// seats, every seat at its own position.
func venueBody(name string, sections, rows, perRow int) map[string]any {
	secs := make([]map[string]any, sections)
	for s := range sections {
		rs := make([]map[string]any, rows)
		for r := range rows {
			seats := make([]map[string]any, perRow)
			for n := range perRow {
				seats[n] = map[string]any{"number": n + 1, "x": (s*(perRow+2) + n) * 10, "y": r * 12}
			}
			rs[r] = map[string]any{"label": fmt.Sprintf("R%d", r+1), "seats": seats}
		}
		secs[s] = map[string]any{"name": fmt.Sprintf("Section %d", s+1), "rows": rs}
	}
	return map[string]any{"name": name, "city": "Pune", "address": "1 Main Road", "sections": secs}
}

func decode[T any](t *testing.T, res response) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(res.body, &v), string(res.body))
	return v
}

func errorFields(t *testing.T, res response) map[string]string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Fields map[string]string `json:"fields"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.body, &body), string(res.body))
	require.Equal(t, "VALIDATION_FAILED", body.Error.Code)
	return body.Error.Details.Fields
}

func TestVenuesAPI(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)
	api := base + "/api/v1"
	anonymous := newClient(t)
	customer := loggedInClient(t, base, dbURL, "customer@example.com", "customer")
	organizer := loggedInClient(t, base, dbURL, "organizer@example.com", "organizer")
	admin := loggedInClient(t, base, dbURL, "admin@example.com", "admin")

	t.Run("anonymous callers must log in for organizer endpoints", func(t *testing.T) {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			var body any
			if method == http.MethodPost {
				body = venueBody("Hall", 1, 1, 1)
			}
			res := anonymous.do(t, method, api+"/org/venues", body)
			assert.Equal(t, http.StatusUnauthorized, res.status, method)
			assert.Equal(t, "UNAUTHENTICATED", errorCode(t, res))
		}
	})

	t.Run("customers are forbidden", func(t *testing.T) {
		res := customer.do(t, http.MethodPost, api+"/org/venues", venueBody("Hall", 1, 1, 1))
		assert.Equal(t, http.StatusForbidden, res.status)
		assert.Equal(t, "FORBIDDEN", errorCode(t, res))

		res = customer.do(t, http.MethodGet, api+"/org/venues", nil)
		assert.Equal(t, http.StatusForbidden, res.status)

		res = customer.do(t, http.MethodGet, api+"/org/venues/"+uuid.NewString(), nil)
		assert.Equal(t, http.StatusForbidden, res.status)
	})

	var imported apigen.Venue
	t.Run("an organizer imports a venue", func(t *testing.T) {
		res := organizer.do(t, http.MethodPost, api+"/org/venues", venueBody(" Riverside Hall ", 2, 3, 4))
		require.Equal(t, http.StatusCreated, res.status, string(res.body))
		imported = decode[apigen.Venue](t, res)

		assert.Equal(t, "Riverside Hall", imported.Name)
		assert.Equal(t, "Pune", imported.City)
		assert.Equal(t, "1 Main Road", imported.Address)
		assert.Equal(t, 24, imported.SeatCount)
		assert.Equal(t, 91, imported.Width, "largest x (90) + 1")
		assert.Equal(t, 25, imported.Height, "largest y (24) + 1")
		require.Len(t, imported.Sections, 2)
		assert.Equal(t, "Section 2", imported.Sections[1].Name)
		assert.Equal(t, 1, imported.Sections[1].SortOrder)
		assert.Equal(t, 12, imported.Sections[1].SeatCount)
		assert.WithinDuration(t, time.Now(), imported.CreatedAt, time.Minute)
	})
	require.NotEqual(t, uuid.Nil, imported.Id)

	t.Run("organizers and admins list and read every venue", func(t *testing.T) {
		res := admin.do(t, http.MethodPost, api+"/org/venues", venueBody("Admin Hall", 1, 1, 2))
		require.Equal(t, http.StatusCreated, res.status, string(res.body))

		for _, c := range []*client{organizer, admin} {
			res := c.do(t, http.MethodGet, api+"/org/venues", nil)
			require.Equal(t, http.StatusOK, res.status, string(res.body))
			list := decode[apigen.VenueList](t, res)
			require.Len(t, list.Items, 2)
			assert.Equal(t, "Admin Hall", list.Items[0].Name, "newest first")
			assert.Equal(t, imported.Id, list.Items[1].Id)
			assert.Equal(t, 24, list.Items[1].SeatCount)

			res = c.do(t, http.MethodGet, api+"/org/venues/"+imported.Id.String(), nil)
			require.Equal(t, http.StatusOK, res.status, string(res.body))
			assert.Equal(t, imported, decode[apigen.Venue](t, res))
		}
	})

	t.Run("the layout is public and cached for good", func(t *testing.T) {
		res := anonymous.do(t, http.MethodGet, api+"/venues/"+imported.Id.String()+"/layout", nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))
		assert.Equal(t, "public, max-age=31536000, immutable", res.header.Get("Cache-Control"))
		assert.Equal(t, `"layout-v1-`+imported.Id.String()+`"`, res.header.Get("ETag"), "a strong ETag (no W/ prefix)")

		l := decode[apigen.VenueLayout](t, res)
		assert.Equal(t, imported.Id, l.VenueId)
		assert.Equal(t, 91, l.Width)
		assert.Equal(t, 25, l.Height)
		assert.Equal(t, []string{"Section 1", "Section 2"}, l.Sections)
		for _, column := range [][]int{l.SeatSection, l.SeatNumber, l.SeatX, l.SeatY} {
			assert.Len(t, column, 24)
		}
		assert.Len(t, l.SeatRow, 24)
		// seat_idx 13: section 2, row R1, seat 2.
		assert.Equal(t, []any{1, "R1", 2, 70, 0}, []any{l.SeatSection[13], l.SeatRow[13], l.SeatNumber[13], l.SeatX[13], l.SeatY[13]})

		again := anonymous.do(t, http.MethodGet, api+"/venues/"+imported.Id.String()+"/layout", nil)
		assert.Equal(t, res.body, again.body, "the same bytes every time, as the ETag promises")
	})

	t.Run("unknown venues are not found", func(t *testing.T) {
		missing := uuid.NewString()
		res := organizer.do(t, http.MethodGet, api+"/org/venues/"+missing, nil)
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "NOT_FOUND", errorCode(t, res))

		res = anonymous.do(t, http.MethodGet, api+"/venues/"+missing+"/layout", nil)
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "NOT_FOUND", errorCode(t, res))
		assert.NotContains(t, res.header.Get("Cache-Control"), "immutable", "errors must not be cached for a year")
	})

	t.Run("a malformed venue id is a validation error, after authentication", func(t *testing.T) {
		res := anonymous.do(t, http.MethodGet, api+"/venues/not-a-uuid/layout", nil)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Equal(t, map[string]string{"path.venueId": "has an invalid format"}, errorFields(t, res))

		res = organizer.do(t, http.MethodGet, api+"/org/venues/not-a-uuid", nil)
		assert.Equal(t, http.StatusBadRequest, res.status)
		assert.Contains(t, errorFields(t, res), "path.venueId")

		// Protected route: an anonymous caller learns nothing from validation.
		res = anonymous.do(t, http.MethodGet, api+"/org/venues/not-a-uuid", nil)
		assert.Equal(t, http.StatusUnauthorized, res.status)
		assert.Equal(t, "UNAUTHENTICATED", errorCode(t, res))
	})
}

func TestVenuesAPI_ValidationErrors(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)
	api := base + "/api/v1"
	organizer := loggedInClient(t, base, dbURL, "organizer@example.com", "organizer")

	type edit func(b map[string]any)
	section := func(b map[string]any, i int) map[string]any { return b["sections"].([]map[string]any)[i] }
	row := func(b map[string]any, s, r int) map[string]any { return section(b, s)["rows"].([]map[string]any)[r] }
	seat := func(b map[string]any, s, r, n int) map[string]any { return row(b, s, r)["seats"].([]map[string]any)[n] }

	tests := []struct {
		name  string
		edit  edit
		field string
	}{
		// Checked against the OpenAPI schema before the handler runs.
		{"missing sections", func(b map[string]any) { delete(b, "sections") }, "sections"},
		{"unknown field", func(b map[string]any) { b["capacity"] = 10 }, "capacity"},
		{"seat number zero", func(b map[string]any) { seat(b, 0, 0, 0)["number"] = 0 }, "sections.0.rows.0.seats.0.number"},
		{"negative coordinate", func(b map[string]any) { seat(b, 0, 1, 0)["y"] = -1 }, "sections.0.rows.1.seats.0.y"},
		// Checked by the venues service.
		{"blank name", func(b map[string]any) { b["name"] = "   " }, "name"},
		{"duplicate section name", func(b map[string]any) { section(b, 1)["name"] = "section 1" }, "sections.1.name"},
		{"duplicate seat in a section", func(b map[string]any) { seat(b, 0, 0, 1)["number"] = 1 }, "sections.0.rows.0.seats.1.number"},
		{"two seats at one position", func(b map[string]any) { seat(b, 1, 0, 0)["x"] = 0 }, "sections.1.rows.0.seats.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := venueBody("Hall", 2, 2, 2)
			tt.edit(b)
			res := organizer.do(t, http.MethodPost, api+"/org/venues", b)
			assert.Equal(t, http.StatusBadRequest, res.status, string(res.body))
			assert.Contains(t, errorFields(t, res), tt.field)
		})
	}

	res := organizer.do(t, http.MethodGet, api+"/org/venues", nil)
	require.Equal(t, http.StatusOK, res.status)
	assert.Empty(t, decode[apigen.VenueList](t, res).Items, "no invalid import stored anything")
}

// The largest allowed venue fits in one request under the default body
// limit (HTTP_MAX_BODY_BYTES, 1 MiB) and its layout comes back whole.
func TestVenuesAPI_TwentyThousandSeats(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)
	api := base + "/api/v1"
	organizer := loggedInClient(t, base, dbURL, "organizer@example.com", "organizer")

	body := venueBody("Stadium", 20, 25, 40) // 20,000 seats
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	t.Logf("import request: %d bytes", len(raw))
	require.Less(t, len(raw), 1<<20)

	start := time.Now()
	res := organizer.do(t, http.MethodPost, api+"/org/venues", body)
	require.Equal(t, http.StatusCreated, res.status, string(res.body))
	t.Logf("POST /org/venues with 20,000 seats: %s (includes the test client's spec check)", time.Since(start))
	v := decode[apigen.Venue](t, res)
	assert.Equal(t, 20_000, v.SeatCount)

	start = time.Now()
	res = newClient(t).do(t, http.MethodGet, api+"/venues/"+v.Id.String()+"/layout", nil)
	require.Equal(t, http.StatusOK, res.status)
	t.Logf("GET layout: %d bytes in %s (includes the test client's spec check)", len(res.body), time.Since(start))
	l := decode[apigen.VenueLayout](t, res)
	assert.Len(t, l.SeatX, 20_000)
	assert.Len(t, l.Sections, 20)

	over := venueBody("Too big", 20, 25, 40)
	over["sections"] = append(over["sections"].([]map[string]any), map[string]any{
		"name": "Extra", "rows": []map[string]any{{"label": "A", "seats": []map[string]any{{"number": 1, "x": 99999, "y": 99999}}}},
	})
	res = organizer.do(t, http.MethodPost, api+"/org/venues", over)
	assert.Equal(t, http.StatusBadRequest, res.status)
	assert.Equal(t, "must have at most 20000 seats in total, got 20001", errorFields(t, res)["sections"])
}
