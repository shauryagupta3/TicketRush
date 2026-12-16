package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
	"github.com/shauryagupta3/TicketRush/backend/internal/seatfixture"
)

// API tests for publishing, the event seat map and the seat status
// snapshot. Venues, drafts and tiers are arranged with SQL (seatfixture):
// their endpoints are placeholders in this branch (steps 07 and 08).

// seatsPool opens a pool on the test database for fixtures.
func seatsPool(t *testing.T, dbURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dbURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

// draftWithTiers creates, for organizer email, a venue of sections x
// seatsPerSection seats and a draft on it with one tier per section
// (section i at tier i, sort order i), ready to publish.
func draftWithTiers(t *testing.T, pool *pgxpool.Pool, email string, sections, seatsPerSection int) (uuid.UUID, seatfixture.Venue) {
	t.Helper()
	org := seatfixture.UserID(t, pool, email)
	venue := seatfixture.NewVenue(t, pool, org, sections, seatsPerSection)
	eventID := seatfixture.NewEvent(t, pool, venue.ID, org, 30*24*time.Hour)
	for i, section := range venue.Sections {
		tier := seatfixture.NewTiers(t, pool, eventID, seatfixture.Tier{Name: "Tier " + string(rune('A'+i)), PricePaise: int64(50000 * (i + 1)), SortOrder: i})
		seatfixture.MapSection(t, pool, eventID, section, tier[0])
	}
	return eventID, venue
}

type apiErrorDetails struct {
	Error struct {
		Code    string `json:"code"`
		Details struct {
			Sections []uuid.UUID `json:"sections"`
		} `json:"details"`
	} `json:"error"`
}

func TestSeats_PublishSeatMapAndStatus(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)
	api := base + "/api/v1"
	pool := seatsPool(t, dbURL)
	org := loggedInClient(t, base, dbURL, "org@example.com", "organizer")
	customer := loggedInClient(t, base, dbURL, "cus@example.com", "customer")
	other := loggedInClient(t, base, dbURL, "other@example.com", "organizer")
	anon := newClient(t)
	eventID, venue := draftWithTiers(t, pool, "org@example.com", 3, 10)
	publish := api + "/org/events/" + eventID.String() + "/publish"
	seatMap := api + "/events/" + eventID.String() + "/seatmap"
	status := api + "/events/" + eventID.String() + "/seats/status"

	t.Run("nothing is public before publishing", func(t *testing.T) {
		for _, url := range []string{seatMap, status} {
			res := anon.do(t, http.MethodGet, url, nil)
			assert.Equal(t, http.StatusNotFound, res.status, url)
			assert.Equal(t, "NOT_FOUND", errorCode(t, res))
		}
	})

	t.Run("only the owner or an admin may publish", func(t *testing.T) {
		res := anon.do(t, http.MethodPost, publish, nil)
		assert.Equal(t, http.StatusUnauthorized, res.status)

		for _, c := range []*client{customer, other} {
			res = c.do(t, http.MethodPost, publish, nil)
			assert.Equal(t, http.StatusForbidden, res.status)
			assert.Equal(t, "FORBIDDEN", errorCode(t, res))
		}

		res = org.do(t, http.MethodPost, api+"/org/events/"+uuid.NewString()+"/publish", nil)
		assert.Equal(t, http.StatusNotFound, res.status)
	})

	t.Run("an unmapped section blocks publishing and is named", func(t *testing.T) {
		_, err := pool.Exec(context.Background(), "DELETE FROM event_section_tiers WHERE event_id = $1 AND section_id = $2", eventID, venue.Sections[1])
		require.NoError(t, err)

		res := org.do(t, http.MethodPost, publish, nil)

		assert.Equal(t, http.StatusUnprocessableEntity, res.status, string(res.body))
		var body apiErrorDetails
		require.NoError(t, json.Unmarshal(res.body, &body))
		assert.Equal(t, "EVENT_NOT_PUBLISHABLE", body.Error.Code)
		assert.Equal(t, []uuid.UUID{venue.Sections[1]}, body.Error.Details.Sections)

		var tierB uuid.UUID
		require.NoError(t, pool.QueryRow(context.Background(), "SELECT id FROM price_tiers WHERE event_id = $1 AND name = 'Tier B'", eventID).Scan(&tierB))
		seatfixture.MapSection(t, pool, eventID, venue.Sections[1], tierB)
	})

	t.Run("the owner publishes", func(t *testing.T) {
		res := org.do(t, http.MethodPost, publish, nil)

		require.Equal(t, http.StatusOK, res.status, string(res.body))
		var detail apigen.EventDetail
		require.NoError(t, json.Unmarshal(res.body, &detail))
		assert.Equal(t, eventID, detail.Id)
		assert.Equal(t, apigen.EventStatusPUBLISHED, detail.Status)
		require.NotNil(t, detail.SeatTotal)
		assert.Equal(t, 30, *detail.SeatTotal)
		assert.NotNil(t, detail.PublishedAt)

		res = org.do(t, http.MethodPost, publish, nil)
		assert.Equal(t, http.StatusUnprocessableEntity, res.status)
		assert.Equal(t, "EVENT_NOT_EDITABLE", errorCode(t, res))
	})

	var etag string
	t.Run("seat map with long cache and a strong ETag", func(t *testing.T) {
		res := anon.do(t, http.MethodGet, seatMap, nil)

		require.Equal(t, http.StatusOK, res.status, string(res.body))
		assert.Equal(t, "public, max-age=86400", res.header.Get("Cache-Control"))
		etag = res.header.Get("ETag")
		assert.Regexp(t, `^"[0-9a-f]{32}"$`, etag, "small responses are not compressed, so the ETag stays strong")
		var m apigen.EventSeatMap
		require.NoError(t, json.Unmarshal(res.body, &m))
		assert.Equal(t, venue.ID, m.VenueId)
		require.Len(t, m.Tiers, 3)
		assert.Equal(t, []string{"Tier A", "Tier B", "Tier C"}, []string{m.Tiers[0].Name, m.Tiers[1].Name, m.Tiers[2].Name})
		want := make([]int, 30)
		for i := range want {
			want[i] = i / 10
		}
		assert.Equal(t, want, m.SeatTier)
	})

	t.Run("a client with the current copy gets 304", func(t *testing.T) {
		for _, inm := range []string{etag, "W/" + etag} {
			res := seatsRequest(t, http.MethodGet, seatMap, http.Header{"If-None-Match": {inm}}, false)
			assert.Equal(t, http.StatusNotModified, res.status, inm)
			assert.Empty(t, res.body)
			assert.Equal(t, etag, res.header.Get("ETag"))
			assert.Equal(t, "public, max-age=86400", res.header.Get("Cache-Control"))
		}
		res := seatsRequest(t, http.MethodGet, seatMap, http.Header{"If-None-Match": {`"stale"`}}, false)
		assert.Equal(t, http.StatusOK, res.status)
	})

	t.Run("seat status snapshot", func(t *testing.T) {
		_, err := pool.Exec(context.Background(), `
			UPDATE event_seats SET status = 'HELD', hold_id = gen_random_uuid(), held_until = now() + interval '8 minutes', version = 1
			WHERE event_id = $1 AND seat_idx = 3`, eventID)
		require.NoError(t, err)

		res := anon.do(t, http.MethodGet, status, nil)

		require.Equal(t, http.StatusOK, res.status, string(res.body))
		assert.Equal(t, "no-store", res.header.Get("Cache-Control"))
		var s apigen.SeatStatus
		require.NoError(t, json.Unmarshal(res.body, &s))
		assert.Equal(t, eventID, s.EventId)
		assert.Equal(t, "AAAH"+string(bytes.Repeat([]byte("A"), 26)), s.Status)
		require.Len(t, s.Versions, 30)
		assert.Equal(t, int64(1), s.Versions[3])
		assert.WithinDuration(t, time.Now(), s.AsOf, time.Minute)
	})

	t.Run("unknown events", func(t *testing.T) {
		for _, path := range []string{"/seatmap", "/seats/status"} {
			res := anon.do(t, http.MethodGet, api+"/events/"+uuid.NewString()+path, nil)
			assert.Equal(t, http.StatusNotFound, res.status)
		}
	})
}

// The 20,000-seat venue end to end: publish time, and the response sizes
// with and without gzip, for docs/steps/09-publish-seatmap.md.
func TestSeats_TwentyThousandSeatsOverHTTP(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)
	api := base + "/api/v1"
	pool := seatsPool(t, dbURL)
	org := loggedInClient(t, base, dbURL, "org@example.com", "organizer")
	eventID, _ := draftWithTiers(t, pool, "org@example.com", 20, 1000)

	start := time.Now()
	res := org.do(t, http.MethodPost, api+"/org/events/"+eventID.String()+"/publish", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	t.Logf("POST publish (20,000 seats): %s", time.Since(start))

	measure := func(label, path string) {
		t.Helper()
		url := api + "/events/" + eventID.String() + path
		seatsRequest(t, http.MethodGet, url, nil, false) // warm up

		plain, plainTime := timedSeatsRequest(t, url, nil)
		zipped, zipTime := timedSeatsRequest(t, url, http.Header{"Accept-Encoding": {"gzip"}})

		require.Equal(t, http.StatusOK, plain.status)
		require.Equal(t, http.StatusOK, zipped.status)
		assert.Empty(t, plain.header.Get("Content-Encoding"))
		assert.Equal(t, "gzip", zipped.header.Get("Content-Encoding"))
		assert.Equal(t, "Accept-Encoding", zipped.header.Get("Vary"))
		assert.Less(t, zipped.wireBytes, plain.wireBytes/3)
		t.Logf("GET %s (%s): %d bytes, median %s without gzip; %d bytes, median %s with gzip (%.1f%%)",
			path, label, plain.wireBytes, plainTime, zipped.wireBytes, zipTime, 100*float64(zipped.wireBytes)/float64(plain.wireBytes))

		if path == "/seats/status" {
			var a, b apigen.SeatStatus
			require.NoError(t, json.Unmarshal(plain.body, &a))
			require.NoError(t, json.Unmarshal(zipped.body, &b))
			assert.Equal(t, a.Status, b.Status, "same snapshot after decompression")
			assert.Equal(t, a.Versions, b.Versions)
			return
		}
		assert.True(t, bytes.Equal(plain.body, zipped.body), "same seat map after decompression")
		// Compressed: the ETag is weakened, and sending it back still
		// gets a 304.
		etag := zipped.header.Get("ETag")
		assert.Regexp(t, `^W/"[0-9a-f]{32}"$`, etag)
		assert.Equal(t, plain.header.Get("ETag"), etag[2:])
		again := seatsRequest(t, http.MethodGet, url, http.Header{"Accept-Encoding": {"gzip"}, "If-None-Match": {etag}}, true)
		assert.Equal(t, http.StatusNotModified, again.status)
	}

	measure("just published", "/seats/status")
	measure("just published", "/seatmap")

	// Mid-sale: about 45% sold and 5% held, versions spread out. Random
	// statuses compress far less than a uniform string.
	_, err := pool.Exec(context.Background(), `
		UPDATE event_seats SET
		    status     = CASE WHEN r < 0.45 THEN 'SOLD' WHEN r < 0.50 THEN 'HELD' ELSE 'AVAILABLE' END,
		    hold_id    = CASE WHEN r >= 0.45 AND r < 0.50 THEN gen_random_uuid() END,
		    held_until = CASE WHEN r >= 0.45 AND r < 0.50 THEN now() + interval '8 minutes' END,
		    version    = floor(random() * 12)::bigint
		FROM (SELECT id AS seat_id, random() AS r FROM event_seats WHERE event_id = $1) AS pick
		WHERE event_seats.id = pick.seat_id`, eventID)
	require.NoError(t, err)
	measure("mid-sale", "/seats/status")
}

// timedSeatsRequest makes the same request five times and returns the last
// response and the median duration.
func timedSeatsRequest(t *testing.T, url string, header http.Header) (seatsResponse, time.Duration) {
	t.Helper()
	durations := make([]time.Duration, 5)
	var res seatsResponse
	for i := range durations {
		res = seatsRequest(t, http.MethodGet, url, header, true)
		durations[i] = res.elapsed
	}
	slices.Sort(durations)
	return res, durations[len(durations)/2]
}

type seatsResponse struct {
	status    int
	header    http.Header
	body      []byte // decompressed
	wireBytes int    // as sent over the connection
	// elapsed is the HTTP round trip until the last byte, without the
	// test's own decompression and spec check.
	elapsed time.Duration
}

// seatsRequest sends a request with the given headers and full control over
// compression (Go's transport would otherwise ask for gzip and decompress
// silently, hiding the sizes), decompresses the body when gunzip is set and
// the server compressed it, and checks the response against the OpenAPI
// spec like client.do does.
func seatsRequest(t *testing.T, method, url string, header http.Header, gunzip bool) seatsResponse {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, nil)
	require.NoError(t, err)
	for k, v := range header {
		req.Header[k] = v
	}
	httpClient := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	start := time.Now()
	resp, err := httpClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	elapsed := time.Since(start)

	body := raw
	if gunzip && resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		require.NoError(t, err)
		body, err = io.ReadAll(zr)
		require.NoError(t, err)
	}

	doc, err := apigen.GetSpec()
	require.NoError(t, err)
	checked, err := oapi.ValidateResponse(context.Background(), doc, req, resp.StatusCode, resp.Header, body)
	require.NoError(t, err, "%s %s: response does not match backend/api/openapi.yaml", method, url)
	require.True(t, checked, "%s %s: not checked against the spec", method, url)
	return seatsResponse{status: resp.StatusCode, header: resp.Header, body: body, wireBytes: len(raw), elapsed: elapsed}
}
