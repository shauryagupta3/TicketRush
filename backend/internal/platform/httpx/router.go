package httpx

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Router wraps the standard library http.ServeMux (method and path patterns
// such as "GET /api/v1/events/{id}") and adds three things:
//
//   - groups with a path prefix and their own middleware (for example all
//     /api/v1/org routes requiring the organizer role);
//   - recording the matched pattern for logs and metrics (RouteFrom);
//   - 404 and 405 responses in the API error format instead of plain text.
type Router struct {
	mux    *http.ServeMux
	logger *slog.Logger
	prefix string
	mws    []Middleware
}

// NewRouter returns an empty router.
func NewRouter(logger *slog.Logger) *Router {
	return &Router{mux: http.NewServeMux(), logger: logger}
}

// Group returns a router that shares this router's routes but adds prefix to
// every path it registers and runs mws (after this router's own middleware)
// around every handler it registers.
func (rt *Router) Group(prefix string, mws ...Middleware) *Router {
	return &Router{
		mux:    rt.mux,
		logger: rt.logger,
		prefix: rt.prefix + prefix,
		mws:    append(slices.Clone(rt.mws), mws...),
	}
}

// Handle registers h for pattern, which must be "METHOD /path". A GET pattern
// also answers HEAD. It panics on a malformed or duplicate pattern, like
// http.ServeMux, because that is a programming error found at startup.
func (rt *Router) Handle(pattern string, h http.Handler) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || method == "" || !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("httpx: route pattern %q must look like \"GET /path\"", pattern))
	}
	full := method + " " + rt.prefix + path
	rt.mux.Handle(full, recordRoute(full, Chain(h, rt.mws...)))
}

// HandleFunc registers a handler function for pattern; see Handle.
func (rt *Router) HandleFunc(pattern string, f func(http.ResponseWriter, *http.Request)) {
	rt.Handle(pattern, http.HandlerFunc(f))
}

// ServeHTTP dispatches the request to the matching handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if _, pattern := rt.mux.Handler(r); pattern != "" {
		rt.mux.ServeHTTP(w, r)
		return
	}

	// No pattern matched. Let ServeMux decide between 404, 405 (it knows
	// which methods the path supports) and a redirect, capture its answer,
	// and re-send errors in the API format.
	h, _ := rt.mux.Handler(r)
	rec := newResponseRecorder()
	h.ServeHTTP(rec, r)

	switch rec.status {
	case http.StatusNotFound:
		WriteError(w, r, rt.logger, apperr.ErrNotFound)
	case http.StatusMethodNotAllowed:
		if allow := rec.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		WriteError(w, r, rt.logger, apperr.ErrMethodNotAllowed)
	default:
		rec.replay(w)
	}
}

func recordRoute(pattern string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if info := requestInfoFrom(r.Context()); info != nil {
			info.route = pattern
		}
		next.ServeHTTP(w, r)
	})
}

// responseRecorder buffers a response from ServeMux's built-in handlers.
type responseRecorder struct {
	header http.Header
	status int
	body   []byte
}

func newResponseRecorder() *responseRecorder {
	return &responseRecorder{header: http.Header{}, status: http.StatusOK}
}

func (rec *responseRecorder) Header() http.Header { return rec.header }

func (rec *responseRecorder) WriteHeader(status int) { rec.status = status }

func (rec *responseRecorder) Write(b []byte) (int, error) {
	rec.body = append(rec.body, b...)
	return len(b), nil
}

func (rec *responseRecorder) replay(w http.ResponseWriter) {
	for k, v := range rec.header {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body)
}
