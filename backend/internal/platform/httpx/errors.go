package httpx

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// StatusOf maps an error kind to its HTTP status. It is the only place in the
// code base where error kinds become HTTP statuses (docs/spec.md 16.3).
func StatusOf(k apperr.Kind) int {
	switch k {
	case apperr.Invalid:
		return http.StatusBadRequest
	case apperr.Unauthenticated:
		return http.StatusUnauthorized
	case apperr.Forbidden:
		return http.StatusForbidden
	case apperr.NotFound:
		return http.StatusNotFound
	case apperr.MethodNotAllowed:
		return http.StatusMethodNotAllowed
	case apperr.Conflict:
		return http.StatusConflict
	case apperr.Gone:
		return http.StatusGone
	case apperr.TooLarge:
		return http.StatusRequestEntityTooLarge
	case apperr.UnsupportedMediaType:
		return http.StatusUnsupportedMediaType
	case apperr.Unprocessable:
		return http.StatusUnprocessableEntity
	case apperr.RateLimited:
		return http.StatusTooManyRequests
	case apperr.Unavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// ErrorBody is the JSON shape of every error response:
//
//	{"error": {"code": "...", "message": "...", "details": {...}, "request_id": "..."}}
type ErrorBody struct {
	Error ErrorPayload `json:"error"`
}

// ErrorPayload is the inside of ErrorBody.
type ErrorPayload struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
}

// WriteError writes err in the API error format.
//
// An *apperr.Error is sent as is (its cause is never sent). Any other error
// becomes 500 INTERNAL, so internal error text can never leak to a client.
// Server errors (5xx) that wrap a cause are logged here, once, with the
// request's context; that is the single place an unexpected error is logged.
func WriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	ae, ok := apperr.As(err)
	if !ok {
		ae = apperr.ErrInternal.WithCause(err)
	}
	status := StatusOf(ae.Kind)

	if status >= http.StatusInternalServerError && (ae.HasCause() || !ok) {
		logger.ErrorContext(r.Context(), "request failed",
			slog.String("code", ae.Code),
			slog.Any(logging.KeyError, err))
	}

	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(ae.RetryAfter.Seconds()))))
	}

	body := ErrorBody{Error: ErrorPayload{
		Code:      ae.Code,
		Message:   ae.Message,
		Details:   ae.Details,
		RequestID: RequestIDFrom(r.Context()),
	}}
	if werr := WriteJSON(w, status, body); werr != nil && !errors.Is(werr, http.ErrHandlerTimeout) {
		logger.WarnContext(r.Context(), "write error response", slog.Any(logging.KeyError, werr))
	}
}
