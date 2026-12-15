package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// routeUnmatched is logged as the route of requests no pattern matched.
const routeUnmatched = "unmatched"

// requestInfo is filled in while the request travels inward (the router
// records the matched pattern, the auth middleware the user) and read by
// AccessLog on the way out.
type requestInfo struct {
	route string
	attrs []slog.Attr
}

// Annotate adds attributes to the request's access-log line. Inner layers use
// it for facts the access log, which wraps them, cannot see by itself, such as
// the authenticated user. It does nothing outside AccessLog.
func Annotate(ctx context.Context, attrs ...slog.Attr) {
	if info := requestInfoFrom(ctx); info != nil {
		info.attrs = append(info.attrs, attrs...)
	}
}

type requestInfoKey struct{}

func withRequestInfo(ctx context.Context) (context.Context, *requestInfo) {
	info := &requestInfo{}
	return context.WithValue(ctx, requestInfoKey{}, info), info
}

func requestInfoFrom(ctx context.Context) *requestInfo {
	info, _ := ctx.Value(requestInfoKey{}).(*requestInfo)
	return info
}

// RouteFrom returns the route pattern that matched the request, such as
// "GET /api/v1/events/{id}", or "" before routing or when nothing matched.
// Logs and metrics use the pattern instead of the raw path so that
// /events/1 and /events/2 count as the same route.
func RouteFrom(ctx context.Context) string {
	if info := requestInfoFrom(ctx); info != nil {
		return info.route
	}
	return ""
}

// AccessLog writes one log line per request after it finishes: method, path,
// matched route, status, response size and duration. Requests to quietRoutes
// (such as health checks polled every few seconds) are logged at debug level.
// Responses with status 500 and above are logged at warn level.
func AccessLog(logger *slog.Logger, quietRoutes ...string) Middleware {
	quiet := make(map[string]bool, len(quietRoutes))
	for _, r := range quietRoutes {
		quiet[r] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx, info := withRequestInfo(r.Context())
			tw := &trackingWriter{ResponseWriter: w}

			next.ServeHTTP(tw, r.WithContext(ctx))

			status := tw.statusOrOK()
			route := info.route
			if route == "" {
				route = routeUnmatched
			}
			level := slog.LevelInfo
			switch {
			case quiet[route]:
				level = slog.LevelDebug
			case status >= http.StatusInternalServerError:
				level = slog.LevelWarn
			}
			attrs := append([]slog.Attr{
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.String("route", route),
				slog.Int("status", status),
				slog.Int64("bytes", tw.bytes),
				slog.Float64("duration_ms", float64(time.Since(start).Nanoseconds())/1e6),
			}, info.attrs...)
			logger.LogAttrs(ctx, level, "http request", attrs...)
		})
	}
}
