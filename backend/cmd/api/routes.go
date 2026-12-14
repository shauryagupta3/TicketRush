package main

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
)

const (
	routeHealthz = "GET /healthz"
	routeReadyz  = "GET /readyz"
)

// newHandler registers every route and wraps the router in the global
// middleware.
//
// Routes come from two places:
//   - operational endpoints (/healthz, /readyz) registered by hand: they are
//     not part of the public API contract;
//   - every operation in backend/api/openapi.yaml, registered by the
//     generated code under the spec's base URL (/api/v1), each one behind the
//     OpenAPI request validator.
//
// Global middleware order matters (outermost first):
//   - RequestID first, so every later log line carries the ID;
//   - AccessLog next, so it measures and logs everything inside it,
//     including the 500 written by Recover;
//   - Recover innermost, so a panic still produces a logged response.
func newHandler(logger *slog.Logger, health *httpx.Health, doc *openapi3.T, api apigen.StrictServerInterface, maxBodyBytes int64) (http.Handler, error) {
	router := httpx.NewRouter(logger)
	router.HandleFunc(routeHealthz, health.Live)
	router.HandleFunc(routeReadyz, health.Ready)

	baseURL, err := oapi.BaseURL(doc)
	if err != nil {
		return nil, err
	}
	validate, err := oapi.RequestValidator(doc, maxBodyBytes, logger)
	if err != nil {
		return nil, fmt.Errorf("request validator: %w", err)
	}
	strict := apigen.NewStrictHandlerWithOptions(api, nil, apigen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  oapi.RequestErrorHandler(logger),
		ResponseErrorHandlerFunc: oapi.ResponseErrorHandler(logger),
	})
	apigen.HandlerWithOptions(strict, apigen.StdHTTPServerOptions{
		BaseURL:          baseURL,
		BaseRouter:       router,
		Middlewares:      []apigen.MiddlewareFunc{apigen.MiddlewareFunc(validate)},
		ErrorHandlerFunc: oapi.RequestErrorHandler(logger),
	})

	return httpx.Chain(router,
		httpx.RequestID(),
		httpx.AccessLog(logger, routeHealthz, routeReadyz),
		httpx.Recover(logger),
	), nil
}
