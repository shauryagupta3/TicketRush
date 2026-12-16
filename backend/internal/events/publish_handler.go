package events

import (
	"context"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

// seatMapCacheControl lets browsers and CDNs keep a seat map for a day:
// it never changes after publishing. After a day the client revalidates
// with If-None-Match and gets a 304 that costs one single-row query.
const seatMapCacheControl = "public, max-age=86400"

// EventDetailReader returns an event as the API shows it (EventDetail).
// The mapping belongs to the rest of the events module (Handler); publish
// answers with it after publishing.
type EventDetailReader interface {
	EventDetail(ctx context.Context, id uuid.UUID) (apigen.EventDetail, error)
}

// The events Handler is the reader cmd/api passes in.
var _ EventDetailReader = (*Handler)(nil)

// PublishHandler implements publishing and the event seat map. It is a
// separate type from Handler so steps 08 and 09 could be built in parallel
// without editing the same file; they may be merged later. It translates
// between API types and PublishService and holds no business rules.
type PublishHandler struct {
	svc     *PublishService
	details EventDetailReader
}

// NewPublishHandler returns the publish handler. details renders the
// published event for the response.
func NewPublishHandler(svc *PublishService, details EventDetailReader) *PublishHandler {
	return &PublishHandler{svc: svc, details: details}
}

// PublishEvent publishes a draft and returns the published event.
func (h *PublishHandler) PublishEvent(ctx context.Context, req apigen.PublishEventRequestObject) (apigen.PublishEventResponseObject, error) {
	if _, err := h.svc.Publish(ctx, req.EventId); err != nil {
		return nil, err
	}
	detail, err := h.details.EventDetail(ctx, req.EventId)
	if err != nil {
		return nil, err
	}
	return apigen.PublishEvent200JSONResponse(detail), nil
}

// GetEventSeatMap returns each seat's tier, or 304 when the client's
// If-None-Match already names the current seat map.
func (h *PublishHandler) GetEventSeatMap(ctx context.Context, req apigen.GetEventSeatMapRequestObject) (apigen.GetEventSeatMapResponseObject, error) {
	var isCurrent func(string) bool
	if inm := req.Params.IfNoneMatch; inm != nil && *inm != "" {
		isCurrent = func(etag string) bool { return httpx.ETagMatch(*inm, etag) }
	}
	m, err := h.svc.SeatMap(ctx, req.EventId, isCurrent)
	if err != nil {
		return nil, err
	}
	cacheControl, etag := seatMapCacheControl, m.ETag
	if m.NotModified {
		return apigen.GetEventSeatMap304Response{
			Headers: apigen.GetEventSeatMap304ResponseHeaders{CacheControl: &cacheControl, ETag: &etag},
		}, nil
	}
	tiers := make([]apigen.PriceTier, len(m.Tiers))
	for i, t := range m.Tiers {
		tiers[i] = apigen.PriceTier{Id: t.ID, Name: t.Name, PricePaise: t.PricePaise, Color: t.Color, SortOrder: t.SortOrder}
	}
	return apigen.GetEventSeatMap200JSONResponse{
		Body: apigen.EventSeatMap{
			EventId:  m.EventID,
			VenueId:  m.VenueID,
			Tiers:    tiers,
			SeatTier: m.SeatTier,
		},
		Headers: apigen.GetEventSeatMap200ResponseHeaders{CacheControl: &cacheControl, ETag: &etag},
	}, nil
}
