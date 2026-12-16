package venues

import (
	"context"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// errNotImplemented marks the placeholders of the step 07 contract commit.
// Step 07 replaces every use; none may remain when the step is merged.
var errNotImplemented = apperr.New(apperr.Unavailable, "NOT_IMPLEMENTED", "Not implemented yet.")

// Handler implements the venue operations of the OpenAPI spec.
type Handler struct{}

// NewHandler returns the venues handler.
func NewHandler() *Handler { return &Handler{} }

// ImportVenue imports a venue layout. Placeholder.
func (h *Handler) ImportVenue(context.Context, apigen.ImportVenueRequestObject) (apigen.ImportVenueResponseObject, error) {
	return nil, errNotImplemented
}

// ListVenues lists venues. Placeholder.
func (h *Handler) ListVenues(context.Context, apigen.ListVenuesRequestObject) (apigen.ListVenuesResponseObject, error) {
	return nil, errNotImplemented
}

// GetVenue returns one venue. Placeholder.
func (h *Handler) GetVenue(context.Context, apigen.GetVenueRequestObject) (apigen.GetVenueResponseObject, error) {
	return nil, errNotImplemented
}

// GetVenueLayout returns a venue's seat positions. Placeholder.
func (h *Handler) GetVenueLayout(context.Context, apigen.GetVenueLayoutRequestObject) (apigen.GetVenueLayoutResponseObject, error) {
	return nil, errNotImplemented
}
