package events

import (
	"context"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Handler implements the event operations of the OpenAPI spec. It translates
// between generated API types and the service; it holds no business rules.
type Handler struct {
	svc *Service
}

// NewHandler returns the events handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// ListEvents searches published events.
func (h *Handler) ListEvents(ctx context.Context, req apigen.ListEventsRequestObject) (apigen.ListEventsResponseObject, error) {
	prm := req.Params
	page, err := h.svc.Search(ctx, SearchFilter{
		City:     prm.City,
		Category: (*string)(prm.Category),
		From:     prm.From,
		To:       prm.To,
		Query:    prm.Q,
		Cursor:   valueOr(prm.Cursor, ""),
		Limit:    valueOr(prm.Limit, 0),
	})
	if err != nil {
		return nil, err
	}
	return apigen.ListEvents200JSONResponse(toAPIPage(page)), nil
}

// GetEvent returns a published or cancelled event.
func (h *Handler) GetEvent(ctx context.Context, req apigen.GetEventRequestObject) (apigen.GetEventResponseObject, error) {
	d, err := h.svc.Get(ctx, req.EventId)
	if err != nil {
		return nil, err
	}
	return apigen.GetEvent200JSONResponse(toAPIDetail(d)), nil
}

// CreateEvent creates a draft owned by the caller.
func (h *Handler) CreateEvent(ctx context.Context, req apigen.CreateEventRequestObject) (apigen.CreateEventResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	b := req.Body
	d, err := h.svc.Create(ctx, NewEvent{
		VenueID:       b.VenueId,
		Title:         b.Title,
		Description:   valueOr(b.Description, ""),
		Category:      string(b.Category),
		StartsAt:      b.StartsAt,
		SaleOpensAt:   b.SaleOpensAt,
		HighDemand:    b.HighDemand,
		AdmissionRate: b.AdmissionRate,
		AdmissionCap:  b.AdmissionCap,
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateEvent201JSONResponse(toAPIDetail(d)), nil
}

// ListOrgEvents lists the caller's events (every event for admins).
func (h *Handler) ListOrgEvents(ctx context.Context, req apigen.ListOrgEventsRequestObject) (apigen.ListOrgEventsResponseObject, error) {
	page, err := h.svc.ListOwn(ctx, valueOr(req.Params.Cursor, ""), valueOr(req.Params.Limit, 0))
	if err != nil {
		return nil, err
	}
	return apigen.ListOrgEvents200JSONResponse(toAPIPage(page)), nil
}

// GetOrgEvent returns one of the caller's events, drafts included.
func (h *Handler) GetOrgEvent(ctx context.Context, req apigen.GetOrgEventRequestObject) (apigen.GetOrgEventResponseObject, error) {
	d, err := h.svc.GetOwn(ctx, req.EventId)
	if err != nil {
		return nil, err
	}
	return apigen.GetOrgEvent200JSONResponse(toAPIDetail(d)), nil
}

// UpdateEvent changes the fields present in the body.
func (h *Handler) UpdateEvent(ctx context.Context, req apigen.UpdateEventRequestObject) (apigen.UpdateEventResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	b := req.Body
	d, err := h.svc.Update(ctx, req.EventId, EventChanges{
		Title:         b.Title,
		Description:   b.Description,
		Category:      (*string)(b.Category),
		StartsAt:      b.StartsAt,
		SaleOpensAt:   b.SaleOpensAt,
		HighDemand:    b.HighDemand,
		AdmissionRate: b.AdmissionRate,
		AdmissionCap:  b.AdmissionCap,
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateEvent200JSONResponse(toAPIDetail(d)), nil
}

// SetEventTiers replaces the tiers and the section mapping of a draft.
func (h *Handler) SetEventTiers(ctx context.Context, req apigen.SetEventTiersRequestObject) (apigen.SetEventTiersResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	in := TiersInput{
		Tiers:    make([]TierInput, len(req.Body.Tiers)),
		Sections: make([]SectionInput, len(req.Body.Sections)),
	}
	for i, t := range req.Body.Tiers {
		in.Tiers[i] = TierInput{Name: t.Name, PricePaise: t.PricePaise, Color: t.Color}
	}
	for i, s := range req.Body.Sections {
		in.Sections[i] = SectionInput{SectionID: s.SectionId, Tier: s.Tier}
	}
	d, err := h.svc.SetTiers(ctx, req.EventId, in)
	if err != nil {
		return nil, err
	}
	return apigen.SetEventTiers200JSONResponse(toAPIDetail(d)), nil
}

// EventDetail returns any event, drafts included, as the organizer API shows
// it, without checking who asks: callers check access themselves. Publishing
// (step 09) uses it for its response, so both answer with the same shape.
func (h *Handler) EventDetail(ctx context.Context, id uuid.UUID) (apigen.EventDetail, error) {
	d, err := h.svc.Detail(ctx, id)
	if err != nil {
		return apigen.EventDetail{}, err
	}
	return toAPIDetail(d), nil
}

func toAPIPage(p Page) apigen.EventPage {
	out := apigen.EventPage{Items: make([]apigen.EventSummary, len(p.Items))}
	for i, s := range p.Items {
		out.Items[i] = toAPISummary(s)
	}
	if p.NextCursor != "" {
		out.NextCursor = &p.NextCursor
	}
	return out
}

func toAPISummary(s Summary) apigen.EventSummary {
	return apigen.EventSummary{
		Id:             s.ID,
		Title:          s.Title,
		Category:       apigen.EventCategory(s.Category),
		StartsAt:       s.StartsAt,
		SaleOpensAt:    s.SaleOpensAt,
		Status:         apigen.EventStatus(s.Status),
		SaleState:      apigen.SaleState(s.SaleState),
		HighDemand:     s.HighDemand,
		Venue:          apigen.EventVenue{Id: s.Venue.ID, Name: s.Venue.Name, City: s.Venue.City},
		PriceFromPaise: s.PriceFromPaise,
	}
}

func toAPIDetail(d Detail) apigen.EventDetail {
	out := apigen.EventDetail{
		Id:             d.ID,
		Title:          d.Title,
		Description:    d.Description,
		Category:       apigen.EventCategory(d.Category),
		StartsAt:       d.StartsAt,
		SaleOpensAt:    d.SaleOpensAt,
		Status:         apigen.EventStatus(d.Status),
		SaleState:      apigen.SaleState(d.SaleState),
		HighDemand:     d.HighDemand,
		AdmissionRate:  d.AdmissionRate,
		AdmissionCap:   d.AdmissionCap,
		Venue:          apigen.EventVenue{Id: d.Venue.ID, Name: d.Venue.Name, City: d.Venue.City},
		OrganizerId:    d.OrganizerID,
		PriceFromPaise: d.PriceFromPaise,
		SeatTotal:      d.SeatTotal,
		Tiers:          make([]apigen.PriceTier, len(d.Tiers)),
		SectionTiers:   make([]apigen.SectionTier, len(d.SectionTiers)),
		PublishedAt:    d.PublishedAt,
		CancelledAt:    d.CancelledAt,
		CreatedAt:      d.CreatedAt,
		ServerTime:     d.ServerTime,
	}
	for i, t := range d.Tiers {
		out.Tiers[i] = apigen.PriceTier{Id: t.ID, Name: t.Name, PricePaise: t.PricePaise, Color: t.Color, SortOrder: t.SortOrder}
	}
	for i, s := range d.SectionTiers {
		out.SectionTiers[i] = apigen.SectionTier{SectionId: s.SectionID, SectionName: s.SectionName, TierId: s.TierID}
	}
	return out
}
