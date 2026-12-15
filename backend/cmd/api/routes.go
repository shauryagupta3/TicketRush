package main

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
)

const (
	routeHealthz = "GET /healthz"
	routeReadyz  = "GET /readyz"
)

// handlerDeps is everything newHandler needs.
type handlerDeps struct {
	logger       *slog.Logger
	health       *httpx.Health
	doc          *openapi3.T
	api          apigen.StrictServerInterface
	verifier     auth.TokenVerifier
	maxBodyBytes int64
}

// newHandler registers every route and wraps the router in the global
// middleware.
//
// Routes come from two places:
//   - operational endpoints (/healthz, /readyz) registered by hand: they are
//     not part of the public API contract;
//   - every operation in backend/api/openapi.yaml, registered by the
//     generated code under the spec's base URL (/api/v1).
//
// Each spec operation runs behind, in this order:
//  1. Authenticate: bearer token check where the spec's `security` asks for
//     it. First, so an anonymous caller learns nothing from validation errors.
//  2. RequestValidator: the request must match the spec.
//
// Global middleware order matters (outermost first):
//   - RequestID first, so every later log line carries the ID;
//   - AccessLog next, so it measures and logs everything inside it,
//     including the 500 written by Recover;
//   - Recover innermost, so a panic still produces a logged response.
func newHandler(d handlerDeps) (http.Handler, error) {
	router := httpx.NewRouter(d.logger)
	router.HandleFunc(routeHealthz, d.health.Live)
	router.HandleFunc(routeReadyz, d.health.Ready)

	baseURL, err := oapi.BaseURL(d.doc)
	if err != nil {
		return nil, err
	}
	validate, err := oapi.RequestValidator(d.doc, d.maxBodyBytes, d.logger)
	if err != nil {
		return nil, fmt.Errorf("request validator: %w", err)
	}
	requirements, err := oapi.AuthRequirements(d.doc)
	if err != nil {
		return nil, fmt.Errorf("auth requirements: %w", err)
	}
	authenticate := auth.Authenticate(d.verifier, oapi.RequiresAuth(requirements), d.logger)

	writeResponseError := oapi.ResponseErrorHandler(d.logger)
	strict := apigen.NewStrictHandlerWithOptions(d.api, nil, apigen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: oapi.RequestErrorHandler(d.logger),
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			// A failed refresh also deletes the dead refresh cookie.
			if cookie, ok := auth.SetCookieOnError(err); ok {
				w.Header().Add("Set-Cookie", cookie)
			}
			writeResponseError(w, r, err)
		},
	})
	apigen.HandlerWithOptions(strict, apigen.StdHTTPServerOptions{
		BaseURL:    baseURL,
		BaseRouter: router,
		// The generated code applies these in order, so the last one runs first.
		Middlewares: []apigen.MiddlewareFunc{
			apigen.MiddlewareFunc(validate),
			apigen.MiddlewareFunc(authenticate),
		},
		ErrorHandlerFunc: oapi.RequestErrorHandler(d.logger),
	})

	return httpx.Chain(router,
		httpx.RequestID(),
		httpx.AccessLog(d.logger, routeHealthz, routeReadyz),
		httpx.Recover(d.logger),
	), nil
}
