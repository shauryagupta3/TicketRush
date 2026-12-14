// Package apperr defines the error type that business code returns and that
// the HTTP layer turns into an API error response.
//
// Business packages never deal with HTTP status codes. They return an *Error
// with a Kind (what sort of failure it is) and a Code (the stable,
// machine-readable name from docs/spec.md section 16.3). Package httpx maps
// the Kind to an HTTP status in exactly one place.
package apperr

import (
	"errors"
	"time"
)

// Kind classifies an error. Each kind maps to one HTTP status.
type Kind uint8

// Error kinds, from the client's point of view.
const (
	// Internal is an unexpected failure on our side. Its details are never sent to the client.
	Internal Kind = iota
	// Invalid means the request itself is malformed or fails validation.
	Invalid
	// Unauthenticated means the caller is not (or no longer) logged in.
	Unauthenticated
	// Forbidden means the caller is known but not allowed to do this.
	Forbidden
	// NotFound means the resource does not exist or belongs to someone else.
	NotFound
	// MethodNotAllowed means the path exists but not for this HTTP method.
	MethodNotAllowed
	// Conflict means the request clashes with the current state (a seat is taken).
	Conflict
	// Gone means the resource existed but has expired (a hold).
	Gone
	// TooLarge means the request body exceeds the size limit.
	TooLarge
	// UnsupportedMediaType means the body is not in a format we accept.
	UnsupportedMediaType
	// Unprocessable means the request is well formed but breaks a business rule.
	Unprocessable
	// RateLimited means the caller sent too many requests.
	RateLimited
	// Unavailable means a dependency is down or overloaded; retrying later may work.
	Unavailable
)

var kindNames = [...]string{
	Internal:             "internal",
	Invalid:              "invalid",
	Unauthenticated:      "unauthenticated",
	Forbidden:            "forbidden",
	NotFound:             "not_found",
	MethodNotAllowed:     "method_not_allowed",
	Conflict:             "conflict",
	Gone:                 "gone",
	TooLarge:             "too_large",
	UnsupportedMediaType: "unsupported_media_type",
	Unprocessable:        "unprocessable",
	RateLimited:          "rate_limited",
	Unavailable:          "unavailable",
}

// String returns the kind's name, used in logs.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// Error is an error the client is allowed to see.
//
// Values are treated as immutable: the With* methods return modified copies,
// so package-level errors such as ErrNotFound can be shared safely.
type Error struct {
	// Kind decides the HTTP status.
	Kind Kind
	// Code is the stable error name clients branch on, e.g. "SEAT_UNAVAILABLE".
	Code string
	// Message is a human-readable explanation safe to show to the client.
	Message string
	// Details carries structured extra data, e.g. {"seats": [41, 42]}.
	Details map[string]any
	// RetryAfter, when positive, is sent as the Retry-After header.
	RetryAfter time.Duration

	cause error
}

// New returns an error with the given kind, code and client-safe message.
func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Error implements the error interface. The text includes the cause, so it is
// for logs only; the client receives Code and Message.
func (e *Error) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.Message + ": " + e.cause.Error()
	}
	return e.Code + ": " + e.Message
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error { return e.cause }

// Is reports whether target is an *Error with the same Code. This makes
// errors.Is(err, inventory.ErrSeatUnavailable) true even after WithDetails or
// WithCause created a copy.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// WithMessage returns a copy with a different client-safe message.
func (e *Error) WithMessage(message string) *Error {
	c := *e
	c.Message = message
	return &c
}

// WithDetails returns a copy carrying structured details for the client.
func (e *Error) WithDetails(details map[string]any) *Error {
	c := *e
	c.Details = details
	return &c
}

// WithCause returns a copy that wraps err for logging. The cause is never sent
// to the client.
func (e *Error) WithCause(err error) *Error {
	c := *e
	c.cause = err
	return &c
}

// WithRetryAfter returns a copy that tells the client when to retry.
func (e *Error) WithRetryAfter(d time.Duration) *Error {
	c := *e
	c.RetryAfter = d
	return &c
}

// HasCause reports whether the error wraps an underlying cause.
func (e *Error) HasCause() bool { return e.cause != nil }

// As returns the *Error inside err, if there is one.
func As(err error) (*Error, bool) {
	var ae *Error
	ok := errors.As(err, &ae)
	return ae, ok
}

// Errors shared by every module. Module-specific errors live in each module's
// errors.go. Never modify these values; use the With* methods.
var (
	ErrValidation           = New(Invalid, "VALIDATION_FAILED", "The request is not valid.")
	ErrUnauthenticated      = New(Unauthenticated, "UNAUTHENTICATED", "You need to log in.")
	ErrForbidden            = New(Forbidden, "FORBIDDEN", "You are not allowed to do this.")
	ErrNotFound             = New(NotFound, "NOT_FOUND", "The resource was not found.")
	ErrMethodNotAllowed     = New(MethodNotAllowed, "METHOD_NOT_ALLOWED", "This method is not allowed here.")
	ErrTooLarge             = New(TooLarge, "REQUEST_TOO_LARGE", "The request body is too large.")
	ErrUnsupportedMediaType = New(UnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "The request body must be JSON.")
	ErrRateLimited          = New(RateLimited, "RATE_LIMITED", "Too many requests. Try again later.")
	ErrServiceBusy          = New(Unavailable, "SERVICE_BUSY", "The service is busy. Try again shortly.")
	ErrInternal             = New(Internal, "INTERNAL", "Something went wrong on our side.")
)

// FieldErrors builds a VALIDATION_FAILED error whose details name each
// invalid field, in the shape {"fields": {"email": "must be a valid email"}}.
func FieldErrors(fields map[string]string) *Error {
	return ErrValidation.WithDetails(map[string]any{"fields": fields})
}
