package httpx_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

func TestAccessLog_OneLinePerRequestWithFields(t *testing.T) {
	logger, buf := newLogger()
	rt := httpx.NewRouter(logger)
	rt.HandleFunc("POST /things", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello"))
	})
	h := httpx.Chain(rt, httpx.RequestID(), httpx.AccessLog(logger))
	req := httptest.NewRequest(http.MethodPost, "/things", nil)
	req.Header.Set(httpx.HeaderRequestID, "req-7")

	h.ServeHTTP(httptest.NewRecorder(), req)

	lines := logLines(t, buf)
	require.Len(t, lines, 1)
	line := lines[0]
	assert.Equal(t, "http request", line["msg"])
	assert.Equal(t, "INFO", line["level"])
	assert.Equal(t, "POST", line["method"])
	assert.Equal(t, "/things", line["path"])
	assert.Equal(t, "POST /things", line["route"])
	assert.InDelta(t, 201, line["status"], 0)
	assert.InDelta(t, 5, line["bytes"], 0)
	// Only presence is checked: on Windows the monotonic clock advances once
	// per timer tick, so a fast request can measure exactly 0.
	assert.Contains(t, line, "duration_ms")
	assert.Equal(t, "req-7", line[logging.KeyRequestID])
}

func TestAccessLog_IncludesAnnotationsFromInnerLayers(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.AccessLog(logger)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		httpx.Annotate(r.Context(), slog.String("user_id", "u-1"))
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, "u-1", logLines(t, buf)[0]["user_id"])
}

func TestAnnotate_OutsideAccessLogIsHarmless(t *testing.T) {
	assert.NotPanics(t, func() { httpx.Annotate(context.Background(), slog.String("k", "v")) })
}

func TestAccessLog_HandlerThatWritesNothingIsLoggedAs200(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.AccessLog(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	assert.InDelta(t, 200, logLines(t, buf)[0]["status"], 0)
}

func TestAccessLog_Levels(t *testing.T) {
	logger, buf := newLogger()
	rt := httpx.NewRouter(logger)
	rt.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	rt.HandleFunc("GET /fail", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	h := httpx.Chain(rt, httpx.AccessLog(logger, "GET /healthz"))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/fail", nil))

	lines := logLines(t, buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "DEBUG", lines[0]["level"], "quiet routes log at debug")
	assert.Equal(t, "WARN", lines[1]["level"], "5xx logs at warn")
}

func TestAccessLog_SeesStatusWrittenByRecover(t *testing.T) {
	logger, buf := newLogger()
	h := httpx.Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}), httpx.AccessLog(logger), httpx.Recover(logger))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	lines := logLines(t, buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "panic in handler", lines[0]["msg"])
	assert.InDelta(t, 500, lines[1]["status"], 0)
}
