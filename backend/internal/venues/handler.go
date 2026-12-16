package venues

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// layoutCacheControl lets browsers and proxies keep a layout for a year
// without asking again: a venue's layout never changes after import (to
// change one, import a new venue, which gets a new ID and URL).
const layoutCacheControl = "public, max-age=31536000, immutable"

// layoutETagVersion changes if the layout response format ever changes, so
// caches holding the old format do not match the new one.
const layoutETagVersion = "v1"

// Handler implements the venue operations of the OpenAPI spec. It translates
// between generated API types and the service; it holds no business rules.
type Handler struct {
	svc *Service
}

// NewHandler returns the venues handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// ImportVenue imports a venue layout.
func (h *Handler) ImportVenue(ctx context.Context, req apigen.ImportVenueRequestObject) (apigen.ImportVenueResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	v, err := h.svc.Import(ctx, fromAPIImport(*req.Body))
	if err != nil {
		return nil, err
	}
	return apigen.ImportVenue201JSONResponse(toAPIVenue(v)), nil
}

// ListVenues lists every venue, newest first.
func (h *Handler) ListVenues(ctx context.Context, _ apigen.ListVenuesRequestObject) (apigen.ListVenuesResponseObject, error) {
	list, err := h.svc.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]apigen.VenueSummary, len(list))
	for i, v := range list {
		items[i] = apigen.VenueSummary{
			Id: v.ID, Name: v.Name, City: v.City, Address: v.Address,
			SeatCount: v.SeatCount, CreatedAt: v.CreatedAt,
		}
	}
	return apigen.ListVenues200JSONResponse{Items: items}, nil
}

// GetVenue returns one venue with its sections.
func (h *Handler) GetVenue(ctx context.Context, req apigen.GetVenueRequestObject) (apigen.GetVenueResponseObject, error) {
	v, err := h.svc.Get(ctx, req.VenueId)
	if err != nil {
		return nil, err
	}
	return apigen.GetVenue200JSONResponse(toAPIVenue(v)), nil
}

// GetVenueLayout returns a venue's seat positions with long-lived cache
// headers.
func (h *Handler) GetVenueLayout(ctx context.Context, req apigen.GetVenueLayoutRequestObject) (apigen.GetVenueLayoutResponseObject, error) {
	l, err := h.svc.Layout(ctx, req.VenueId)
	if err != nil {
		return nil, err
	}
	cacheControl := layoutCacheControl
	etag := layoutETag(l.VenueID)
	return apigen.GetVenueLayout200JSONResponse{
		Body: apigen.VenueLayout{
			VenueId:     l.VenueID,
			Width:       l.Width,
			Height:      l.Height,
			Sections:    l.Sections,
			SeatSection: l.SeatSection,
			SeatRow:     l.SeatRow,
			SeatNumber:  l.SeatNumber,
			SeatX:       l.SeatX,
			SeatY:       l.SeatY,
		},
		Headers: apigen.GetVenueLayout200ResponseHeaders{CacheControl: &cacheControl, ETag: &etag},
	}, nil
}

// layoutETag is a strong validator derived from the venue ID alone: the
// layout behind an ID never changes, so the ID identifies its bytes.
func layoutETag(id uuid.UUID) string {
	return fmt.Sprintf(`"layout-%s-%s"`, layoutETagVersion, id)
}

func fromAPIImport(b apigen.VenueImport) NewVenue {
	in := NewVenue{Name: b.Name, City: b.City, Sections: make([]NewSection, len(b.Sections))}
	if b.Address != nil {
		in.Address = *b.Address
	}
	for i, sec := range b.Sections {
		rows := make([]NewRow, len(sec.Rows))
		for j, row := range sec.Rows {
			seats := make([]NewSeat, len(row.Seats))
			for k, seat := range row.Seats {
				seats[k] = NewSeat{Number: seat.Number, X: seat.X, Y: seat.Y}
			}
			rows[j] = NewRow{Label: row.Label, Seats: seats}
		}
		in.Sections[i] = NewSection{Name: sec.Name, Rows: rows}
	}
	return in
}

func toAPIVenue(v Venue) apigen.Venue {
	sections := make([]apigen.VenueSection, len(v.Sections))
	for i, sec := range v.Sections {
		sections[i] = apigen.VenueSection{Id: sec.ID, Name: sec.Name, SortOrder: sec.SortOrder, SeatCount: sec.SeatCount}
	}
	return apigen.Venue{
		Id: v.ID, Name: v.Name, City: v.City, Address: v.Address,
		SeatCount: v.SeatCount, Width: v.Width, Height: v.Height,
		Sections: sections, CreatedAt: v.CreatedAt,
	}
}
