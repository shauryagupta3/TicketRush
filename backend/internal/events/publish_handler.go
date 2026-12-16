package events

import (
	"context"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// PublishHandler implements publishing and the event seat map. It is a
// separate type from Handler so steps 08 and 09 could be built in parallel
// without editing the same file; they may be merged later.
type PublishHandler struct{}

// NewPublishHandler returns the publish handler.
func NewPublishHandler() *PublishHandler { return &PublishHandler{} }

// PublishEvent publishes a draft. Placeholder until step 09.
func (h *PublishHandler) PublishEvent(context.Context, apigen.PublishEventRequestObject) (apigen.PublishEventResponseObject, error) {
	return nil, errPublishNotImplemented
}

// GetEventSeatMap returns each seat's tier. Placeholder until step 09.
func (h *PublishHandler) GetEventSeatMap(context.Context, apigen.GetEventSeatMapRequestObject) (apigen.GetEventSeatMapResponseObject, error) {
	return nil, errPublishNotImplemented
}
