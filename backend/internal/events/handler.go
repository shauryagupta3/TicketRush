package events

import (
	"context"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// errNotImplemented marks the placeholders of the step 08 contract commit.
// Step 08 replaces every use; none may remain when the step is merged.
var errNotImplemented = apperr.New(apperr.Unavailable, "NOT_IMPLEMENTED", "Not implemented yet.")

// Handler implements the event operations of the OpenAPI spec.
type Handler struct{}

// NewHandler returns the events handler.
func NewHandler() *Handler { return &Handler{} }

// ListEvents searches published events. Placeholder.
func (h *Handler) ListEvents(context.Context, apigen.ListEventsRequestObject) (apigen.ListEventsResponseObject, error) {
	return nil, errNotImplemented
}

// GetEvent returns a published event. Placeholder.
func (h *Handler) GetEvent(context.Context, apigen.GetEventRequestObject) (apigen.GetEventResponseObject, error) {
	return nil, errNotImplemented
}

// CreateEvent creates a draft. Placeholder.
func (h *Handler) CreateEvent(context.Context, apigen.CreateEventRequestObject) (apigen.CreateEventResponseObject, error) {
	return nil, errNotImplemented
}

// ListOrgEvents lists the caller's events. Placeholder.
func (h *Handler) ListOrgEvents(context.Context, apigen.ListOrgEventsRequestObject) (apigen.ListOrgEventsResponseObject, error) {
	return nil, errNotImplemented
}

// GetOrgEvent returns one of the caller's events. Placeholder.
func (h *Handler) GetOrgEvent(context.Context, apigen.GetOrgEventRequestObject) (apigen.GetOrgEventResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateEvent changes an event. Placeholder.
func (h *Handler) UpdateEvent(context.Context, apigen.UpdateEventRequestObject) (apigen.UpdateEventResponseObject, error) {
	return nil, errNotImplemented
}

// SetEventTiers replaces tiers and the section mapping. Placeholder.
func (h *Handler) SetEventTiers(context.Context, apigen.SetEventTiersRequestObject) (apigen.SetEventTiersResponseObject, error) {
	return nil, errNotImplemented
}
