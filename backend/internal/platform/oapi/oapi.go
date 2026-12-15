// Package oapi connects the OpenAPI contract (backend/api/openapi.yaml) to the
// HTTP layer:
//
//   - RequestValidator checks every request against the spec before the
//     handler runs (types, required fields, enums, lengths, unknown fields,
//     content type) and answers VALIDATION_FAILED with per-field details;
//   - RequestErrorHandler and ResponseErrorHandler plug the generated strict
//     server into the API error format;
//   - ResponseValidator lets tests check that responses match the spec
//     (contract tests).
//
// It does not import the generated package, so it works for any spec.
package oapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

// RequestValidator returns middleware that validates each request against doc.
// Request bodies are limited to maxBodyBytes before validation reads them.
// Authentication is not checked here; auth middleware does that (step 05).
func RequestValidator(doc *openapi3.T, maxBodyBytes int64, logger *slog.Logger) (httpx.Middleware, error) {
	router, err := legacy.NewRouter(doc)
	if err != nil {
		return nil, fmt.Errorf("build OpenAPI router: %w", err)
	}
	opts := &openapi3filter.Options{
		MultiError:                        true,
		AuthenticationFunc:                openapi3filter.NoopAuthenticationFunc,
		RejectWhenRequestBodyNotSpecified: true,
		SchemaValidationOptions:           formatValidators(),
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
			}
			route, pathParams, err := router.FindRoute(r)
			if err != nil {
				// The generated server only puts this middleware on spec
				// operations, so a miss means the spec and routes disagree.
				httpx.WriteError(w, r, logger, apperr.ErrInternal.WithCause(fmt.Errorf("route not in OpenAPI spec: %w", err)))
				return
			}
			in := &openapi3filter.RequestValidationInput{
				Request:    r,
				PathParams: pathParams,
				Route:      route,
				Options:    opts,
			}
			if err := openapi3filter.ValidateRequest(r.Context(), in); err != nil {
				httpx.WriteError(w, r, logger, requestError(err))
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// uuidPattern accepts any UUID version. kin-openapi's built-in UUID pattern
// only allows versions 1-5 and would reject every UUIDv7 we generate.
const uuidPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`

// formatValidators enables checking of the string formats the spec uses,
// for this validator only (no global state).
func formatValidators() []openapi3.SchemaValidationOption {
	return []openapi3.SchemaValidationOption{
		openapi3.WithStringFormatValidators(map[string]openapi3.StringFormatValidator{
			"uuid":  openapi3.NewRegexpFormatValidator(uuidPattern),
			"email": openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForEmail),
		}),
	}
}

// requestError turns kin-openapi validation errors into one API error.
//
// Only short, fixed reasons ("minimum string length is 1") reach the client.
// The full error text, which embeds the schema and the submitted value, is
// kept as the cause for logs only.
func requestError(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return apperr.ErrTooLarge
	}

	fields := map[string]string{}
	for _, e := range flatten(err) {
		reqErr, ok := e.(*openapi3filter.RequestError) //nolint:errorlint // flatten already unwrapped
		if !ok {
			continue
		}
		if strings.Contains(reqErr.Reason, "header Content-Type has unexpected value") {
			return apperr.ErrUnsupportedMediaType
		}
		switch {
		case reqErr.Parameter != nil:
			fields[reqErr.Parameter.In+"."+reqErr.Parameter.Name] = reason(reqErr)
		case reqErr.RequestBody != nil:
			addBodyErrors(fields, reqErr)
		}
	}

	if len(fields) > 0 {
		return apperr.FieldErrors(fields).WithCause(err)
	}
	return apperr.ErrValidation.WithCause(err)
}

// addBodyErrors records one entry per schema violation inside the body, keyed
// by the JSON path of the offending field ("seats", "address.city", or "body"
// for the body as a whole).
func addBodyErrors(fields map[string]string, reqErr *openapi3filter.RequestError) {
	schemaErrs := schemaErrors(reqErr.Err)
	if len(schemaErrs) == 0 {
		fields["body"] = reason(reqErr)
		return
	}
	for _, se := range schemaErrs {
		pointer := se.JSONPointer()
		msg := se.Reason
		if name, ok := propertyIn(msg, " is unsupported"); ok {
			// additionalProperties: false. The pointer is the parent object;
			// the unknown field's name is only in the reason.
			pointer = append(pointer, name)
			msg = "is not a known field"
		} else if name, ok := propertyIn(msg, " is missing"); ok {
			// The pointer usually already ends at the missing field.
			if len(pointer) == 0 || pointer[len(pointer)-1] != name {
				pointer = append(pointer, name)
			}
			msg = "is required"
		}
		key := strings.Join(pointer, ".")
		if key == "" {
			key = "body"
		}
		fields[key] = msg
	}
}

// propertyIn extracts the field name from kin-openapi reasons of the form
// `property "name" is unsupported`.
func propertyIn(reason, suffix string) (string, bool) {
	rest, ok := strings.CutPrefix(reason, "property ")
	if !ok {
		return "", false
	}
	name, ok := strings.CutSuffix(rest, suffix)
	if !ok {
		return "", false
	}
	return strings.Trim(name, `"`), true
}

func schemaErrors(err error) []*openapi3.SchemaError {
	var out []*openapi3.SchemaError
	for _, e := range flatten(err) {
		var se *openapi3.SchemaError
		if errors.As(e, &se) {
			out = append(out, se)
		}
	}
	return out
}

// flatten expands kin-openapi's nesting into single errors. With MultiError
// on, the shape is MultiError → *RequestError (one per parameter or body) →
// MultiError → *SchemaError (one per violation). Exact type checks are used
// on purpose: errors.As would look through a RequestError into its inner
// MultiError and lose which parameter or body the violations belong to.
func flatten(err error) []error {
	switch e := err.(type) { //nolint:errorlint // exact shape needed, see above
	case openapi3.MultiError:
		var out []error
		for _, inner := range e {
			out = append(out, flatten(inner)...)
		}
		return out
	case *openapi3filter.RequestError:
		inner, ok := e.Err.(openapi3.MultiError) //nolint:errorlint // exact shape needed, see above
		if !ok {
			return []error{e}
		}
		out := make([]error, 0, len(inner))
		for _, one := range inner {
			c := *e
			c.Err = one
			out = append(out, &c)
		}
		return out
	default:
		return []error{err}
	}
}

// reason is the short, client-safe explanation of one violation.
func reason(reqErr *openapi3filter.RequestError) string {
	if se := schemaErrors(reqErr.Err); len(se) > 0 {
		return se[0].Reason
	}
	if reqErr.Reason != "" {
		return reqErr.Reason
	}
	return "is not valid"
}

// RequestErrorHandler handles errors the generated code hits while reading a
// request (bad path or query parameter, undecodable body). Validation normally
// catches these first.
func RequestErrorHandler(logger *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if _, ok := apperr.As(err); !ok {
			err = apperr.ErrValidation.WithMessage("The request could not be read.").WithCause(err)
		}
		httpx.WriteError(w, r, logger, err)
	}
}

// ResponseErrorHandler handles an error returned by a strict handler: it is
// written in the API error format (apperr errors keep their code; anything
// else becomes 500 INTERNAL).
func ResponseErrorHandler(logger *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		httpx.WriteError(w, r, logger, err)
	}
}

// BaseURL returns the path of the spec's first server ("/api/v1"), which
// prefixes every operation path.
func BaseURL(doc *openapi3.T) (string, error) {
	if len(doc.Servers) == 0 {
		return "", errors.New("OpenAPI spec has no servers entry")
	}
	return strings.TrimSuffix(doc.Servers[0].URL, "/"), nil
}

// AuthRequirements reads the spec's `security` sections and returns, per route
// pattern ("POST /api/v1/auth/login", the same patterns httpx.RouteFrom
// reports), whether the operation needs an authenticated user.
//
// An operation that sets `security: []` is public. Anything else, including
// an operation without a security section that inherits the document's
// default, requires authentication.
func AuthRequirements(doc *openapi3.T) (map[string]bool, error) {
	base, err := BaseURL(doc)
	if err != nil {
		return nil, err
	}
	requirements := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			security := op.Security
			if security == nil {
				security = &doc.Security
			}
			requirements[method+" "+base+path] = len(*security) > 0
		}
	}
	return requirements, nil
}

// RequiresAuth turns AuthRequirements into the check the auth middleware
// uses. Routes missing from the table are treated as protected (deny by
// default), so a mismatch between routing and the spec fails safe.
func RequiresAuth(requirements map[string]bool) func(*http.Request) bool {
	return func(r *http.Request) bool {
		required, known := requirements[httpx.RouteFrom(r.Context())]
		return required || !known
	}
}

// FindRoute exposes route lookup for tests and tools.
func FindRoute(doc *openapi3.T, r *http.Request) (*routers.Route, map[string]string, error) {
	router, err := legacy.NewRouter(doc)
	if err != nil {
		return nil, nil, err
	}
	return router.FindRoute(r)
}

// ValidateResponse checks one recorded response against doc. checked reports
// whether the request matched a spec operation at all: requests such as
// /healthz are not in the spec and are not checked. Contract tests should
// require checked for spec routes, so a lookup problem cannot silently turn
// every check into a no-op.
func ValidateResponse(ctx context.Context, doc *openapi3.T, req *http.Request, status int, header http.Header, body []byte) (checked bool, err error) {
	// Look the route up the way the server sees the request: path and query
	// only. A client-side request carries scheme, host and port, which do not
	// match the spec's relative server URL (/api/v1).
	serverSide := req.Clone(ctx)
	serverSide.URL = &url.URL{Path: req.URL.Path, RawPath: req.URL.RawPath, RawQuery: req.URL.RawQuery}

	route, pathParams, err := FindRoute(doc, serverSide)
	if err != nil {
		return false, nil //nolint:nilerr // not a spec operation: nothing to check
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: serverSide, PathParams: pathParams, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		},
		Status: status,
		Header: header,
		Options: &openapi3filter.Options{
			MultiError:              true,
			IncludeResponseStatus:   true,
			SchemaValidationOptions: formatValidators(),
		},
	}
	in.SetBodyBytes(body)
	return true, openapi3filter.ValidateResponse(ctx, in)
}
