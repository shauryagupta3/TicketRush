package events

import "time"

// Status is an event's stored status (docs/spec.md 5.5).
type Status string

// The stored statuses. DRAFT → PUBLISHED → CANCELLED is the only path.
const (
	StatusDraft     Status = "DRAFT"
	StatusPublished Status = "PUBLISHED"
	StatusCancelled Status = "CANCELLED"
)

// SaleState is what a customer sees about an event's sale. It is derived
// from the stored status, the sale window and the database clock; it is
// never stored (docs/spec.md 5.5).
type SaleState string

// The sale states.
const (
	SaleDraft     SaleState = "DRAFT"
	SaleUpcoming  SaleState = "UPCOMING"
	SaleLobby     SaleState = "LOBBY"
	SaleOnSale    SaleState = "ON_SALE"
	SaleSoldOut   SaleState = "SOLD_OUT"
	SaleClosed    SaleState = "SALE_CLOSED"
	SaleCancelled SaleState = "CANCELLED"
)

// LobbyLead is how long before the sale opens the waiting-room lobby of a
// high-demand event opens (docs/spec.md 5.5 and 11.1).
const LobbyLead = 15 * time.Minute

// SaleWindow holds what the sale state depends on.
type SaleWindow struct {
	Status      Status
	HighDemand  bool
	SaleOpensAt time.Time
	StartsAt    time.Time
}

// SaleStateAt derives the sale state at now (docs/spec.md 5.5). soldOut says
// whether every seat is sold; it only matters while the sale is open.
//
// The checks run in priority order: the stored status first (a cancelled
// event stays CANCELLED after its start time), then the start time, then the
// sale window. Every boundary is inclusive at its start and exclusive at its
// end, as in the spec: the sale is open from sale_opens_at, closed from
// starts_at, and the lobby opens exactly 15 minutes before the sale.
func SaleStateAt(w SaleWindow, now time.Time, soldOut bool) SaleState {
	switch {
	case w.Status == StatusDraft:
		return SaleDraft
	case w.Status == StatusCancelled:
		return SaleCancelled
	case !now.Before(w.StartsAt):
		return SaleClosed
	case !now.Before(w.SaleOpensAt):
		if soldOut {
			return SaleSoldOut
		}
		return SaleOnSale
	case w.HighDemand && !now.Before(w.SaleOpensAt.Add(-LobbyLead)):
		return SaleLobby
	default:
		return SaleUpcoming
	}
}

// saleOpen reports whether the sale window is open at now, the only time
// sold-out information changes the sale state. Asking SeatAvailability only
// for these events keeps listing pages cheap.
func saleOpen(w SaleWindow, now time.Time) bool {
	return w.Status == StatusPublished && !now.Before(w.SaleOpensAt) && now.Before(w.StartsAt)
}
