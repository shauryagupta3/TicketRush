package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

func TestDemoLayouts_HaveExactSeatCountsAndAreValid(t *testing.T) {
	tests := []struct {
		layout   venues.NewVenue
		seats    int
		sections int
	}{
		{demoArena(), demoArenaSeats, 4},
		{megaStadium(), megaStadiumSeats, 20},
	}
	for _, tt := range tests {
		t.Run(tt.layout.Name, func(t *testing.T) {
			assert.Equal(t, tt.seats, seatCount(tt.layout))
			assert.Len(t, tt.layout.Sections, tt.sections)
			// The same checks POST /org/venues runs: unique names, seats
			// and positions, limits.
			require.NoError(t, venues.Validate(tt.layout))
		})
	}
	assert.Equal(t, venues.MaxSeats, megaStadiumSeats, "the stadium is the largest venue allowed")
}

// The stage is at the top: every seat is below it, and the front row of
// each section is nearer the stage than its back row.
func TestDemoLayouts_StageAtTheTop(t *testing.T) {
	for _, layout := range []venues.NewVenue{demoArena(), megaStadium()} {
		t.Run(layout.Name, func(t *testing.T) {
			for _, sec := range layout.Sections {
				front, back := sec.Rows[0], sec.Rows[len(sec.Rows)-1]
				assert.Greater(t, front.Seats[0].Y, 0, sec.Name)
				assert.Less(t, front.Seats[0].Y, back.Seats[0].Y, "%s: rows go away from the stage", sec.Name)
			}
		})
	}
}

func TestDemoLayouts_SeatsAreNotCramped(t *testing.T) {
	// Neighbouring seats in a row are at least seatPitch apart (minus
	// rounding), so a map drawn at that scale has no overlapping seats.
	for _, layout := range []venues.NewVenue{demoArena(), megaStadium()} {
		for _, sec := range layout.Sections {
			for _, row := range sec.Rows {
				for i := 1; i < len(row.Seats); i++ {
					dx := float64(row.Seats[i].X - row.Seats[i-1].X)
					dy := float64(row.Seats[i].Y - row.Seats[i-1].Y)
					require.GreaterOrEqual(t, dx*dx+dy*dy, float64((seatPitch-1)*(seatPitch-1)),
						"%s %s row %s seats %d-%d", layout.Name, sec.Name, row.Label, i, i+1)
				}
			}
		}
	}
}

func TestDemoLayouts_AreDeterministic(t *testing.T) {
	assert.Equal(t, megaStadium(), megaStadium())
	assert.Equal(t, demoArena(), demoArena())
}

func TestRowLabel(t *testing.T) {
	assert.Equal(t, []string{"A", "Y", "Z", "AA", "AB"}, []string{rowLabel(0), rowLabel(24), rowLabel(25), rowLabel(26), rowLabel(27)})
}
