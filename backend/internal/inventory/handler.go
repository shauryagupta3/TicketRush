package inventory

import (
	"context"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// seatStatusCacheControl: a snapshot is stale within moments during a sale,
// so neither the browser nor any proxy may keep it.
const seatStatusCacheControl = "no-store"

// Handler implements the seat operations of the OpenAPI spec. It translates
// between API types and the service and holds no business rules.
type Handler struct {
	svc *Service
}

// NewHandler returns the inventory handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// GetSeatStatus returns the status snapshot of an event's seats.
func (h *Handler) GetSeatStatus(ctx context.Context, req apigen.GetSeatStatusRequestObject) (apigen.GetSeatStatusResponseObject, error) {
	snap, err := h.svc.Snapshot(ctx, req.EventId)
	if err != nil {
		return nil, err
	}
	cacheControl := seatStatusCacheControl
	return apigen.GetSeatStatus200JSONResponse{
		Body: apigen.SeatStatus{
			EventId:  snap.EventID,
			AsOf:     snap.AsOf,
			Status:   snap.Status,
			Versions: snap.Versions,
		},
		Headers: apigen.GetSeatStatus200ResponseHeaders{CacheControl: &cacheControl},
	}, nil
}
