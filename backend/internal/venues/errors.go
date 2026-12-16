package venues

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// Errors the venues module returns (docs/spec.md 16.3). Layout problems are
// apperr.ErrValidation with details.fields keyed by JSON path (validate.go).
var (
	// ErrVenueNotFound: no venue has this ID.
	ErrVenueNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "The venue was not found.")
)
