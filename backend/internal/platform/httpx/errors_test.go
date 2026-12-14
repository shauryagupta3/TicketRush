package httpx_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

func TestStatusOf_EveryKind(t *testing.T) {
	tests := []struct {
		kind apperr.Kind
		want int
	}{
		{apperr.Internal, 500},
		{apperr.Invalid, 400},
		{apperr.Unauthenticated, 401},
		{apperr.Forbidden, 403},
		{apperr.NotFound, 404},
		{apperr.MethodNotAllowed, 405},
		{apperr.Conflict, 409},
		{apperr.Gone, 410},
		{apperr.TooLarge, 413},
		{apperr.UnsupportedMediaType, 415},
		{apperr.Unprocessable, 422},
		{apperr.RateLimited, 429},
		{apperr.Unavailable, 503},
		{apperr.Kind(99), 500},
	}
	for _, tt := range tests {
		t.Run(tt.kind.String(), func(t *testing.T) {
			assert.Equal(t, tt.want, httpx.StatusOf(tt.kind))
		})
	}
}

// writeError runs WriteError inside RequestID, like a real request.
func writeError(t *testing.T, err error) (*httptest.ResponseRecorder, []map[string]any) {
	t.Helper()
	logger, buf := newLogger()
	h := httpx.RequestID()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, logger, err)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRequestID, "req-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, logLines(t, buf)
}

func TestWriteError_AppErrorIsSentAsIs(t *testing.T) {
	errSeatTaken := apperr.New(apperr.Conflict, "SEAT_UNAVAILABLE", "2 seats are no longer available.")
	err := fmt.Errorf("place hold: %w", errSeatTaken.WithDetails(map[string]any{"seats": []int{41, 42}}))

	rec, logs := writeError(t, err)

	assert.Equal(t, http.StatusConflict, rec.Code)
	body := decodeError(t, rec)
	assert.Equal(t, "SEAT_UNAVAILABLE", body.Code)
	assert.Equal(t, "2 seats are no longer available.", body.Message)
	assert.Equal(t, map[string]any{"seats": []any{41.0, 42.0}}, body.Details)
	assert.Equal(t, "req-1", body.RequestID)
	assert.Empty(t, logs, "client errors are not logged here")
}

func TestWriteError_UnknownErrorBecomesInternalWithoutLeakingText(t *testing.T) {
	rec, logs := writeError(t, errors.New("pq: password authentication failed for user admin"))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	body := decodeError(t, rec)
	assert.Equal(t, "INTERNAL", body.Code)
	assert.NotContains(t, rec.Body.String(), "password")

	require.Len(t, logs, 1)
	assert.Equal(t, "request failed", logs[0]["msg"])
	assert.Equal(t, "req-1", logs[0][logging.KeyRequestID])
	assert.Contains(t, logs[0][logging.KeyError], "password authentication failed")
}

func TestWriteError_ServerErrorWithCauseIsLogged(t *testing.T) {
	rec, logs := writeError(t, apperr.ErrServiceBusy.WithCause(errors.New("lock timeout")))

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Len(t, logs, 1)
	assert.Equal(t, "SERVICE_BUSY", logs[0]["code"])
}

func TestWriteError_ServerErrorWithoutCauseIsNotLogged(t *testing.T) {
	_, logs := writeError(t, apperr.ErrServiceBusy)
	assert.Empty(t, logs)
}

func TestWriteError_RetryAfterRoundsUpToWholeSeconds(t *testing.T) {
	rec, _ := writeError(t, apperr.ErrRateLimited.WithRetryAfter(1500*time.Millisecond))

	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))
}

func TestWriteError_OmitsEmptyDetails(t *testing.T) {
	rec, _ := writeError(t, apperr.ErrNotFound)
	assert.NotContains(t, rec.Body.String(), "details")
}
