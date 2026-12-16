package main

import (
	"fmt"
	"math"

	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

// Layout units are arbitrary integers; the frontend scales a venue's
// bounding box (width x height) to the screen. The demo layouts put
// neighbouring seats 10 units apart and rows 12 units apart, with the stage
// at the top (small y).
const (
	seatPitch = 10
	rowPitch  = 12
)

// Seat counts of the demo venues (docs/spec.md 6.9).
const (
	demoArenaSeats   = 2_000
	megaStadiumSeats = 20_000
)

// demoArena is a 2,000-seat hall in rectangular blocks: a stage across the
// top; a floor block in front of it between two side stands; a wide
// balcony behind them.
//
//	          [      stage      ]
//	[ Left ] [      Floor      ] [ Right ]
//	   [            Balcony            ]
func demoArena() venues.NewVenue {
	const stageRows = 6 // grid rows kept free for the stage
	return venues.NewVenue{
		Name:    "Demo Arena",
		City:    "Pune",
		Address: "1 Demo Road, Pune",
		Sections: []venues.NewSection{
			block("Floor", 16, 25, 17, stageRows),       // 400
			block("Left Stand", 20, 15, 0, stageRows),   // 300
			block("Right Stand", 20, 15, 44, stageRows), // 300
			block("Balcony", 20, 50, 4, stageRows+20+3), // 1,000
		},
	}
}

// block is a rectangular section: rows x perRow seats with its top-left
// seat at grid column col0, grid row row0. Rows are labelled A, B, ... from
// the front (nearest the stage); seats are numbered from 1 left to right.
func block(name string, rows, perRow, col0, row0 int) venues.NewSection {
	sec := venues.NewSection{Name: name, Rows: make([]venues.NewRow, rows)}
	for r := range rows {
		seats := make([]venues.NewSeat, perRow)
		for n := range perRow {
			seats[n] = venues.NewSeat{Number: n + 1, X: (col0 + n) * seatPitch, Y: (row0 + r) * rowPitch}
		}
		sec.Rows[r] = venues.NewRow{Label: rowLabel(r), Seats: seats}
	}
	return sec
}

// megaStadium is a 20,000-seat bowl: two tiers of ten wedge-shaped sections
// fanned around a stage at the top centre, each section 25 rows of 40
// seats.
func megaStadium() venues.NewVenue {
	const (
		perTier   = 10
		rows      = 25
		perRow    = 40
		fromDeg   = 10.0  // the fan spans 10°..170° below the stage
		toDeg     = 170.0 //
		aisleDeg  = 2.0   // gap between neighbouring sections
		lowerR    = 1700  // radius of the first lower-tier row
		concourse = 72    // gap between the tiers
	)
	// The lower tier's first row is the tightest: 40 seats in a 14° wedge
	// at radius 1700 are 10.4 units apart, just over seatPitch.
	upperR := lowerR + rows*rowPitch + concourse
	outerR := upperR + (rows-1)*rowPitch
	// Centre the fan horizontally; the stage sits at y = 0.
	cx := int(math.Ceil(float64(outerR)*math.Cos(fromDeg*math.Pi/180))) + 2*seatPitch
	const cy = 0

	v := venues.NewVenue{Name: "Mega Stadium", City: "Mumbai", Address: "100 Stadium Road, Mumbai"}
	sector := (toDeg - fromDeg) / perTier
	for tier, tierName := range []string{"Lower", "Upper"} {
		r0 := lowerR
		if tier == 1 {
			r0 = upperR
		}
		for i := range perTier {
			start := fromDeg + float64(i)*sector + aisleDeg/2
			v.Sections = append(v.Sections, arc(fmt.Sprintf("%s %d", tierName, i+1),
				rows, perRow, cx, cy, r0, start, start+sector-aisleDeg))
		}
	}
	return v
}

// arc is a wedge-shaped section: rows x perRow seats on concentric arcs
// around (cx, cy), from angle fromDeg to toDeg (degrees, measured from the
// +x axis towards +y, i.e. downwards on screen), the first row at radius r0
// and each further row rowPitch further out.
func arc(name string, rows, perRow, cx, cy, r0 int, fromDeg, toDeg float64) venues.NewSection {
	sec := venues.NewSection{Name: name, Rows: make([]venues.NewRow, rows)}
	step := (toDeg - fromDeg) / float64(perRow) * math.Pi / 180
	from := fromDeg * math.Pi / 180
	for r := range rows {
		radius := float64(r0 + r*rowPitch)
		seats := make([]venues.NewSeat, perRow)
		for n := range perRow {
			angle := from + (float64(n)+0.5)*step
			seats[n] = venues.NewSeat{
				Number: n + 1,
				X:      cx + int(math.Round(radius*math.Cos(angle))),
				Y:      cy + int(math.Round(radius*math.Sin(angle))),
			}
		}
		sec.Rows[r] = venues.NewRow{Label: rowLabel(r), Seats: seats}
	}
	return sec
}

const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// rowLabel gives A..Z, then AA, AB, ...
func rowLabel(i int) string {
	if i < len(letters) {
		return letters[i : i+1]
	}
	return rowLabel(i/len(letters)-1) + letters[i%len(letters):i%len(letters)+1]
}

// seatCount counts the seats of a layout.
func seatCount(v venues.NewVenue) int {
	n := 0
	for _, sec := range v.Sections {
		for _, row := range sec.Rows {
			n += len(row.Seats)
		}
	}
	return n
}
