package events

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSaleStateAt(t *testing.T) {
	opens := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	starts := opens.Add(48 * time.Hour)
	published := SaleWindow{Status: StatusPublished, SaleOpensAt: opens, StartsAt: starts}
	highDemand := published
	highDemand.HighDemand = true
	draft := published
	draft.Status = StatusDraft
	cancelled := published
	cancelled.Status = StatusCancelled

	tests := []struct {
		name    string
		window  SaleWindow
		now     time.Time
		soldOut bool
		want    SaleState
	}{
		{"draft before the sale", draft, opens.Add(-time.Hour), false, SaleDraft},
		{"draft during the sale window", draft, opens.Add(time.Hour), false, SaleDraft},
		{"draft after the start", draft, starts.Add(time.Hour), false, SaleDraft},

		{"cancelled before the sale", cancelled, opens.Add(-time.Hour), false, SaleCancelled},
		{"cancelled during the sale", cancelled, opens.Add(time.Hour), true, SaleCancelled},
		{"cancelled after the start stays cancelled", cancelled, starts.Add(time.Hour), false, SaleCancelled},

		{"upcoming long before", published, opens.Add(-24 * time.Hour), false, SaleUpcoming},
		{"normal event has no lobby", published, opens.Add(-time.Minute), false, SaleUpcoming},
		{"upcoming one nanosecond before the sale", published, opens.Add(-time.Nanosecond), false, SaleUpcoming},
		{"on sale exactly at sale_opens_at", published, opens, false, SaleOnSale},
		{"on sale just before the start", published, starts.Add(-time.Nanosecond), false, SaleOnSale},
		{"sold out during the sale", published, opens.Add(time.Hour), true, SaleSoldOut},
		{"sold out ignored before the sale", published, opens.Add(-time.Hour), true, SaleUpcoming},
		{"closed exactly at starts_at", published, starts, false, SaleClosed},
		{"closed after the start, even if sold out", published, starts.Add(time.Hour), true, SaleClosed},

		{"high demand: upcoming just before the lobby", highDemand, opens.Add(-LobbyLead - time.Nanosecond), false, SaleUpcoming},
		{"high demand: lobby opens exactly 15 min before", highDemand, opens.Add(-LobbyLead), false, SaleLobby},
		{"high demand: lobby one nanosecond before the sale", highDemand, opens.Add(-time.Nanosecond), false, SaleLobby},
		{"high demand: on sale at sale_opens_at", highDemand, opens, false, SaleOnSale},
		{"high demand: sold out", highDemand, opens.Add(time.Minute), true, SaleSoldOut},
		{"high demand: closed at the start", highDemand, starts, false, SaleClosed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, SaleStateAt(tt.window, tt.now, tt.soldOut))
		})
	}
}

func TestSaleStateAt_LobbyCutShortWhenSaleOpensRightBeforeTheStart(t *testing.T) {
	// The start time wins over the lobby: an event that already started is
	// closed even if the lobby window would still be open.
	starts := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	w := SaleWindow{Status: StatusPublished, HighDemand: true, SaleOpensAt: starts.Add(-time.Minute), StartsAt: starts}

	assert.Equal(t, SaleLobby, SaleStateAt(w, starts.Add(-5*time.Minute), false))
	assert.Equal(t, SaleOnSale, SaleStateAt(w, starts.Add(-30*time.Second), false))
	assert.Equal(t, SaleClosed, SaleStateAt(w, starts, false))
}

func TestSaleOpen(t *testing.T) {
	opens := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	w := SaleWindow{Status: StatusPublished, SaleOpensAt: opens, StartsAt: opens.Add(time.Hour)}

	assert.False(t, saleOpen(w, opens.Add(-time.Nanosecond)))
	assert.True(t, saleOpen(w, opens))
	assert.True(t, saleOpen(w, opens.Add(time.Hour-time.Nanosecond)))
	assert.False(t, saleOpen(w, opens.Add(time.Hour)))

	w.Status = StatusDraft
	assert.False(t, saleOpen(w, opens), "drafts have no sale")
	w.Status = StatusCancelled
	assert.False(t, saleOpen(w, opens), "cancelled events have no sale")
}
