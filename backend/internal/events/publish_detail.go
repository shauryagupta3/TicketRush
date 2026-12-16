package events

// INTERIM: this file exists only until steps 08 and 09 are integrated.
// The EventDetail mapping belongs to step 08 (Handler.EventDetail, which
// satisfies EventDetailReader). At integration, cmd/api passes the events
// handler to NewPublishHandler instead, and this file plus the two
// "Interim" queries in db/queries/events_publish.sql are deleted.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/events/publishdb"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
)

// InterimEventDetails is a minimal EventDetailReader so the publish
// endpoint can answer before the events module's own mapping is merged.
// It does not derive SOLD_OUT and applies no visibility rules (it is only
// called right after a successful publish). Replaced at integration.
type InterimEventDetails struct {
	db *db.DB
}

// NewInterimEventDetails returns the interim reader.
func NewInterimEventDetails(database *db.DB) *InterimEventDetails {
	return &InterimEventDetails{db: database}
}

// EventDetail reads an event with its venue, tiers and section mapping.
func (r *InterimEventDetails) EventDetail(ctx context.Context, id uuid.UUID) (apigen.EventDetail, error) {
	q := publishdb.New(r.db.Pool)
	e, err := q.GetInterimEventDetail(ctx, id)
	if db.IsNoRows(err) {
		return apigen.EventDetail{}, ErrPublishEventNotFound
	}
	if err != nil {
		return apigen.EventDetail{}, fmt.Errorf("read event: %w", err)
	}
	tierRows, err := q.ListEventTiers(ctx, id)
	if err != nil {
		return apigen.EventDetail{}, fmt.Errorf("list tiers: %w", err)
	}
	sectionRows, err := q.ListInterimSectionTiers(ctx, id)
	if err != nil {
		return apigen.EventDetail{}, fmt.Errorf("list section tiers: %w", err)
	}

	tiers := make([]apigen.PriceTier, len(tierRows))
	var priceFrom *int64
	for i, t := range tierRows {
		tiers[i] = apigen.PriceTier{Id: t.ID, Name: t.Name, PricePaise: t.PricePaise, Color: t.Color, SortOrder: int(t.SortOrder)}
		if priceFrom == nil || t.PricePaise < *priceFrom {
			p := t.PricePaise
			priceFrom = &p
		}
	}
	sections := make([]apigen.SectionTier, len(sectionRows))
	for i, s := range sectionRows {
		sections[i] = apigen.SectionTier{SectionId: s.SectionID, SectionName: s.SectionName, TierId: s.PriceTierID}
	}
	var seatTotal *int
	if e.SeatTotal != nil {
		n := int(*e.SeatTotal)
		seatTotal = &n
	}
	return apigen.EventDetail{
		Id:             e.ID,
		OrganizerId:    e.OrganizerID,
		Title:          e.Title,
		Description:    e.Description,
		Category:       apigen.EventCategory(e.Category),
		StartsAt:       e.StartsAt,
		SaleOpensAt:    e.SaleOpensAt,
		Status:         apigen.EventStatus(e.Status),
		SaleState:      apigen.SaleState(e.SaleState),
		HighDemand:     e.HighDemand,
		AdmissionRate:  int(e.AdmissionRate),
		AdmissionCap:   int(e.AdmissionCap),
		SeatTotal:      seatTotal,
		PublishedAt:    e.PublishedAt,
		CancelledAt:    e.CancelledAt,
		CreatedAt:      e.CreatedAt,
		PriceFromPaise: priceFrom,
		ServerTime:     e.ServerTime,
		Venue:          apigen.EventVenue{Id: e.VenueID, Name: e.VenueName, City: e.VenueCity},
		Tiers:          tiers,
		SectionTiers:   sections,
	}, nil
}
