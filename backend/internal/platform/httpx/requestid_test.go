package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// serveWithRequestID runs a request through RequestID and returns the ID the
// handler saw and the response.
func serveWithRequestID(t *testing.T, incoming string) (seen string, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := httpx.RequestID()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = httpx.RequestIDFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if incoming != "" {
		req.Header.Set(httpx.HeaderRequestID, incoming)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return seen, rec
}

func TestRequestID_GeneratesUUIDv7WhenMissing(t *testing.T) {
	seen, rec := serveWithRequestID(t, "")

	id, err := uuid.Parse(seen)
	require.NoError(t, err)
	assert.Equal(t, uuid.Version(7), id.Version())
	assert.Equal(t, seen, rec.Header().Get(httpx.HeaderRequestID))
}

func TestRequestID_KeepsAValidIncomingID(t *testing.T) {
	seen, rec := serveWithRequestID(t, "frontend-abc_123.x")

	assert.Equal(t, "frontend-abc_123.x", seen)
	assert.Equal(t, "frontend-abc_123.x", rec.Header().Get(httpx.HeaderRequestID))
}

func TestRequestID_ReplacesUnsafeIncomingIDs(t *testing.T) {
	tests := map[string]string{
		"too long":    strings.Repeat("a", 65),
		"spaces":      "has space",
		"control":     "evil\x07id",
		"non-ascii":   "naïve",
		"punctuation": "a;b",
	}
	for name, incoming := range tests {
		t.Run(name, func(t *testing.T) {
			seen, _ := serveWithRequestID(t, incoming)
			assert.NotEqual(t, incoming, seen)
			_, err := uuid.Parse(seen)
			assert.NoError(t, err)
		})
	}
}

func TestRequestID_AcceptsMaximumLength(t *testing.T) {
	id := strings.Repeat("a", 64)
	seen, _ := serveWithRequestID(t, id)
	assert.Equal(t, id, seen)
}

func TestRequestID_AddsIDToLogLines(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.RequestID()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "inside handler")
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRequestID, "req-42")

	h.ServeHTTP(httptest.NewRecorder(), req)

	lines := logLines(t, buf)
	require.Len(t, lines, 1)
	assert.Equal(t, "req-42", lines[0][logging.KeyRequestID])
}
