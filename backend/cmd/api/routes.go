package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
)

const (
	routeHealthz = "GET /healthz"
	routeReadyz  = "GET /readyz"

	// gzipMinBytes: smaller responses are sent as they are; below about
	// 1 KB the saving is a few hundred bytes at most, not worth the CPU.
	gzipMinBytes = 1024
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
//   - Gzip inside AccessLog, so the logged byte count is what went over
//     the wire, and outside Recover, so the 500 written after a panic is a
//     normal response to it;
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
	writeRequestError := oapi.RequestErrorHandler(d.logger)
	apigen.HandlerWithOptions(strict, apigen.StdHTTPServerOptions{
		BaseURL:    baseURL,
		BaseRouter: router,
		// The generated code applies these in order, so the last one runs first.
		Middlewares: []apigen.MiddlewareFunc{
			apigen.MiddlewareFunc(validate),
			apigen.MiddlewareFunc(authenticate),
		},
		// The generated wrapper parses path, query and cookie parameters
		// before it runs the middlewares above, so a parameter it cannot
		// parse (GET /org/venues/not-a-uuid) arrives here with neither
		// authentication nor the spec validator having run. Authenticate
		// first, so an anonymous caller gets 401 as on every protected
		// route, then report the parameter the way the validator would.
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeRequestError(w, r, parameterError(r, err))
			})).ServeHTTP(w, r)
		},
	})

	return httpx.Chain(router,
		httpx.RequestID(),
		httpx.AccessLog(d.logger, routeHealthz, routeReadyz),
		httpx.Gzip(gzipMinBytes),
		httpx.Recover(d.logger),
	), nil
}

// parameterError turns a parameter error of the generated server into
// VALIDATION_FAILED with details.fields keyed like the spec validator's
// ("path.venueId", "query.limit", "cookie.tr_refresh"). Other errors get
// the generic "could not be read" answer.
func parameterError(r *http.Request, err error) error {
	var (
		name, msg     string
		invalid       *apigen.InvalidParamFormatError
		unmarshal     *apigen.UnmarshalingParamError
		required      *apigen.RequiredParamError
		tooMany       *apigen.TooManyValuesForParamError
		header        *apigen.RequiredHeaderError
		cookieEscaped *apigen.UnescapedCookieParamError
	)
	switch {
	case errors.As(err, &invalid):
		name, msg = invalid.ParamName, "has an invalid format"
	case errors.As(err, &unmarshal):
		name, msg = unmarshal.ParamName, "has an invalid format"
	case errors.As(err, &required):
		name, msg = required.ParamName, "is required"
	case errors.As(err, &tooMany):
		name, msg = tooMany.ParamName, "must be given once"
	case errors.As(err, &header):
		return apperr.FieldErrors(map[string]string{"header." + header.ParamName: "is required"}).WithCause(err)
	case errors.As(err, &cookieEscaped):
		return apperr.FieldErrors(map[string]string{"cookie." + cookieEscaped.ParamName: "has an invalid format"}).WithCause(err)
	default:
		return err
	}
	return apperr.FieldErrors(map[string]string{parameterIn(r, name) + "." + name: msg}).WithCause(err)
}

// parameterIn guesses where a named parameter came from; the generated
// errors carry only the name.
func parameterIn(r *http.Request, name string) string {
	if r.PathValue(name) != "" {
		return "path"
	}
	if _, err := r.Cookie(name); err == nil {
		return "cookie"
	}
	return "query"
}
