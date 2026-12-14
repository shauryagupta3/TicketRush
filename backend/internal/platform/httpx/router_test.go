package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

func TestRouter_PathValuesAndHead(t *testing.T) {
	rt := httpx.NewRouter(logging.Discard())
	rt.HandleFunc("GET /events/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
	})

	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/events/e-1", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"id":"e-1"}`, rec.Body.String())

	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/events/e-1", nil))
	assert.Equal(t, http.StatusOK, rec.Code, "GET routes also answer HEAD")
}

func TestRouter_UnknownPathIsJSONNotFound(t *testing.T) {
	rt := httpx.NewRouter(logging.Discard())
	rt.HandleFunc("GET /events", func(http.ResponseWriter, *http.Request) {})
	rec := httptest.NewRecorder()

	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "NOT_FOUND", decodeError(t, rec).Code)
}

func TestRouter_WrongMethodIsJSONMethodNotAllowedWithAllow(t *testing.T) {
	rt := httpx.NewRouter(logging.Discard())
	rt.HandleFunc("GET /events", func(http.ResponseWriter, *http.Request) {})
	rt.HandleFunc("POST /events", func(http.ResponseWriter, *http.Request) {})
	rec := httptest.NewRecorder()

	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/events", nil))

	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	assert.Equal(t, "METHOD_NOT_ALLOWED", decodeError(t, rec).Code)
	allow := rec.Header().Get("Allow")
	assert.Contains(t, allow, "GET")
	assert.Contains(t, allow, "POST")
}

func TestRouter_RedirectsFromServeMuxAreKept(t *testing.T) {
	rt := httpx.NewRouter(logging.Discard())
	rt.HandleFunc("GET /docs/", func(http.ResponseWriter, *http.Request) {})
	rec := httptest.NewRecorder()

	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))

	// The exact code is ServeMux's choice (301 before Go 1.27, 307 now); the
	// router must pass it through untouched.
	assert.GreaterOrEqual(t, rec.Code, 300)
	assert.Less(t, rec.Code, 400)
	assert.Equal(t, "/docs/", rec.Header().Get("Location"))
}

func TestRouter_GroupAddsPrefixAndMiddlewareInOrder(t *testing.T) {
	var order []string
	mark := func(name string) httpx.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	rt := httpx.NewRouter(logging.Discard())
	api := rt.Group("/api/v1", mark("api"))
	org := api.Group("/org", mark("org"))
	org.HandleFunc("GET /events", func(w http.ResponseWriter, _ *http.Request) {
		order = append(order, "handler")
		w.WriteHeader(http.StatusNoContent)
	})
	api.HandleFunc("GET /events", func(w http.ResponseWriter, _ *http.Request) {
		order = append(order, "public handler")
		w.WriteHeader(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/org/events", nil))
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "api,org,handler", strings.Join(order, ","))

	order = nil
	rt.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	assert.Equal(t, "api,public handler", strings.Join(order, ","), "org middleware must not leak into the parent group")
}

func TestRouter_RecordsMatchedPatternForAccessLog(t *testing.T) {
	logger, buf := newLogger()
	rt := httpx.NewRouter(logger)
	rt.Group("/api/v1").HandleFunc("GET /events/{id}", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET /api/v1/events/{id}", httpx.RouteFrom(r.Context()))
		w.WriteHeader(http.StatusOK)
	})
	h := httpx.Chain(rt, httpx.AccessLog(logger))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/events/42", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/missing", nil))

	lines := logLines(t, buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "GET /api/v1/events/{id}", lines[0]["route"])
	assert.Equal(t, "/api/v1/events/42", lines[0]["path"])
	assert.Equal(t, "unmatched", lines[1]["route"])
	assert.InDelta(t, 404, lines[1]["status"], 0)
}

func TestRouter_RejectsPatternWithoutMethod(t *testing.T) {
	rt := httpx.NewRouter(logging.Discard())
	assert.Panics(t, func() { rt.HandleFunc("/events", func(http.ResponseWriter, *http.Request) {}) })
	assert.Panics(t, func() { rt.HandleFunc("GET events", func(http.ResponseWriter, *http.Request) {}) })
}
