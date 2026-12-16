package inventory

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// Errors the inventory module returns (docs/spec.md 16.3).
var (
	// ErrEventNotFound: no such event, or it has no public seats (a draft).
	ErrEventNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "The event was not found.")
)
