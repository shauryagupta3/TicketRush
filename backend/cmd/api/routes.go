package main

import (
	"log/slog"
	"net/http"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

const (
	routeHealthz = "GET /healthz"
	routeReadyz  = "GET /readyz"
)

// newHandler registers every route and wraps the router in the global
// middleware. Order matters (outermost first):
//
//   - RequestID first, so every later log line carries the ID;
//   - AccessLog next, so it measures and logs everything inside it,
//     including the 500 written by Recover;
//   - Recover innermost, so a panic still produces a logged response.
//
// Module routes are added under /api/v1 from step 05 on.
func newHandler(logger *slog.Logger, health *httpx.Health) http.Handler {
	router := httpx.NewRouter(logger)
	router.HandleFunc(routeHealthz, health.Live)
	router.HandleFunc(routeReadyz, health.Ready)

	return httpx.Chain(router,
		httpx.RequestID(),
		httpx.AccessLog(logger, routeHealthz, routeReadyz),
		httpx.Recover(logger),
	)
}
