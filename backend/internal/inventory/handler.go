package inventory

import (
	"context"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// errNotImplemented marks the placeholders of the step 09 contract commit.
// Step 09 replaces every use; none may remain when the step is merged.
var errNotImplemented = apperr.New(apperr.Unavailable, "NOT_IMPLEMENTED", "Not implemented yet.")

// Handler implements the seat operations of the OpenAPI spec.
type Handler struct{}

// NewHandler returns the inventory handler.
func NewHandler() *Handler { return &Handler{} }

// GetSeatStatus returns the status snapshot of an event's seats. Placeholder.
func (h *Handler) GetSeatStatus(context.Context, apigen.GetSeatStatusRequestObject) (apigen.GetSeatStatusResponseObject, error) {
	return nil, errNotImplemented
}
