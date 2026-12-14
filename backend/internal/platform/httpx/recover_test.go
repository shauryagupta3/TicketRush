package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

func TestRecover_PanicBecomesInternalError(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}), httpx.RequestID(), httpx.Recover(logger))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	body := decodeError(t, rec)
	assert.Equal(t, "INTERNAL", body.Code)
	assert.NotEmpty(t, body.RequestID)
	assert.NotContains(t, rec.Body.String(), "boom")

	lines := logLines(t, buf)
	require.Len(t, lines, 1, "the panic is logged once, not again by WriteError")
	assert.Equal(t, "panic in handler", lines[0]["msg"])
	assert.Equal(t, "boom", lines[0]["panic"])
	assert.Contains(t, lines[0]["stack"], "recover_test.go")
}

func TestRecover_AfterResponseStartedKeepsStatus(t *testing.T) {
	logger, _ := newLogger()
	h := httpx.Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("partial"))
		panic("late")
	}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, "partial", rec.Body.String())
}

func TestRecover_RepanicsErrAbortHandler(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.Recover(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	assert.Empty(t, buf.String())
}

func TestRecover_NoPanicPassesThrough(t *testing.T) {
	logger, _ := newLogger()
	h := httpx.Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusNoContent, rec.Code)
}
