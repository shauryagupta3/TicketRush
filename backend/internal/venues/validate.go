package venues

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Limits of an imported layout. The ones also written in the OpenAPI schema
// (VenueImport*) are repeated here because the seed command imports through
// the service, not over HTTP; TestLimitsMatchTheOpenAPISpec keeps the two in
// step.
const (
	// MaxSeats is the most seats one venue may have (docs/spec.md 6.2).
	MaxSeats = 20_000

	maxNameLen        = 200
	maxCityLen        = 100
	maxAddressLen     = 500
	maxSections       = 100
	maxSectionNameLen = 50
	maxRows           = 200
	maxRowLabelLen    = 10
	maxSeatsPerRow    = 500
	maxSeatNumber     = 10_000
	maxCoordinate     = 100_000

	// maxFieldErrors caps details.fields, so a badly broken 20,000-seat file
	// gives a readable answer instead of thousands of entries.
	maxFieldErrors = 50
)

// NewVenue is a layout to import. Seats are numbered (seat_idx) in the order
// they appear: section by section, row by row, seat by seat.
type NewVenue struct {
	Name     string
	City     string
	Address  string
	Sections []NewSection
}

// NewSection is one section of a NewVenue.
type NewSection struct {
	Name string
	Rows []NewRow
}

// NewRow is one row of seats. A row label may appear in several rows of a
// section (a row split by an aisle) as long as the seat numbers differ.
type NewRow struct {
	Label string
	Seats []NewSeat
}

// NewSeat is one seat: its number within the row and its drawing position.
type NewSeat struct {
	Number int
	X      int
	Y      int
}

// plan is a validated layout, ready to insert: names trimmed, seats flat in
// seat_idx order, bounding box computed.
type plan struct {
	name, city, address string
	sections            []plannedSection
	seats               []plannedSeat
	width, height       int
}

type plannedSection struct {
	name      string
	seatCount int
}

type plannedSeat struct {
	section int // index into plan.sections
	row     string
	number  int
	x, y    int
}

// seatRef points at a seat in the input, for messages about duplicates. Paths
// are only formatted when there is something to report, so validating 20,000
// good seats allocates no strings.
type seatRef struct{ section, row, seat int }

func (r seatRef) path() string {
	return fmt.Sprintf("sections.%d.rows.%d.seats.%d", r.section, r.row, r.seat)
}

type rowSeat struct {
	row    string
	number int
}

type position struct{ x, y int }

// Validate reports every problem with a layout (up to a cap) as one
// VALIDATION_FAILED error, the same checks Import runs. It does not touch
// the database.
func Validate(in NewVenue) error {
	_, err := validate(in)
	return err
}

// validate checks a layout beyond what the OpenAPI schema can say (unique
// section names, unique seats, free positions, the seat limit) and repeats
// the schema's own limits for callers that do not come through HTTP.
func validate(in NewVenue) (plan, error) {
	v := newFieldErrors()
	p := plan{
		name:    strings.TrimSpace(in.Name),
		city:    strings.TrimSpace(in.City),
		address: strings.TrimSpace(in.Address),
	}
	v.text("name", p.name, 1, maxNameLen)
	v.text("city", p.city, 1, maxCityLen)
	v.text("address", p.address, 0, maxAddressLen)
	v.count("sections", len(in.Sections), 1, maxSections, "section")

	// Count first: a layout over the limit is refused without checking (and
	// allocating for) every seat in it.
	total := 0
	for _, sec := range in.Sections {
		for _, row := range sec.Rows {
			total += len(row.Seats)
		}
	}
	if total > MaxSeats {
		v.add("sections", fmt.Sprintf("must have at most %d seats in total, got %d", MaxSeats, total))
		return plan{}, v.err()
	}

	p.sections = make([]plannedSection, 0, len(in.Sections))
	p.seats = make([]plannedSeat, 0, total)
	sectionNames := make(map[string]int, len(in.Sections))
	positions := make(map[position]seatRef, total)
	maxX, maxY := -1, -1

	for si, sec := range in.Sections {
		secPath := fmt.Sprintf("sections.%d", si)
		name := strings.TrimSpace(sec.Name)
		v.text(secPath+".name", name, 1, maxSectionNameLen)
		// Names that differ only in case or spaces would confuse buyers and
		// organizers ("Floor" and "floor"), so they count as duplicates.
		key := strings.ToLower(name)
		if first, dup := sectionNames[key]; dup && name != "" {
			v.add(secPath+".name", fmt.Sprintf("duplicates the name of sections.%d", first))
		} else {
			sectionNames[key] = si
		}
		v.count(secPath+".rows", len(sec.Rows), 1, maxRows, "row")

		seatsInSection := make(map[rowSeat]seatRef)
		sectionSeats := 0
		for ri, row := range sec.Rows {
			rowPath := fmt.Sprintf("%s.rows.%d", secPath, ri)
			label := strings.TrimSpace(row.Label)
			v.text(rowPath+".label", label, 1, maxRowLabelLen)
			v.count(rowPath+".seats", len(row.Seats), 1, maxSeatsPerRow, "seat")

			for ki, seat := range row.Seats {
				ref := seatRef{si, ri, ki}
				if seat.Number < 1 || seat.Number > maxSeatNumber {
					v.add(ref.path()+".number", fmt.Sprintf("must be between 1 and %d", maxSeatNumber))
				}
				if seat.X < 0 || seat.X > maxCoordinate {
					v.add(ref.path()+".x", fmt.Sprintf("must be between 0 and %d", maxCoordinate))
				}
				if seat.Y < 0 || seat.Y > maxCoordinate {
					v.add(ref.path()+".y", fmt.Sprintf("must be between 0 and %d", maxCoordinate))
				}
				rs := rowSeat{label, seat.Number}
				if first, dup := seatsInSection[rs]; dup {
					v.add(ref.path()+".number", fmt.Sprintf("seat %d in row %q is already at %s", seat.Number, label, first.path()))
				} else {
					seatsInSection[rs] = ref
				}
				pos := position{seat.X, seat.Y}
				if first, dup := positions[pos]; dup {
					v.add(ref.path(), fmt.Sprintf("position (%d, %d) is already taken by %s", seat.X, seat.Y, first.path()))
				} else {
					positions[pos] = ref
				}
				maxX, maxY = max(maxX, seat.X), max(maxY, seat.Y)
				p.seats = append(p.seats, plannedSeat{section: si, row: label, number: seat.Number, x: seat.X, y: seat.Y})
				sectionSeats++
			}
		}
		p.sections = append(p.sections, plannedSection{name: name, seatCount: sectionSeats})
	}

	if err := v.err(); err != nil {
		return plan{}, err
	}
	p.width, p.height = maxX+1, maxY+1
	return p, nil
}

// fieldErrors collects messages keyed by JSON path, keeping the first
// message per path and at most maxFieldErrors paths.
type fieldErrors struct {
	fields  map[string]string
	omitted int
}

func newFieldErrors() *fieldErrors {
	return &fieldErrors{fields: map[string]string{}}
}

func (f *fieldErrors) add(path, msg string) {
	if _, ok := f.fields[path]; ok {
		return
	}
	if len(f.fields) >= maxFieldErrors {
		f.omitted++
		return
	}
	f.fields[path] = msg
}

// text checks a trimmed string's length in characters (as Postgres counts
// them in the CHECK constraints). Control characters are refused: they have
// no place in a name, and Postgres rejects NUL in text outright, which would
// otherwise surface as a 500.
func (f *fieldErrors) text(path, s string, minLen, maxLen int) {
	n := utf8.RuneCountInString(s)
	switch {
	case n < minLen && minLen == 1:
		f.add(path, "must not be empty")
	case n > maxLen:
		f.add(path, fmt.Sprintf("must be at most %d characters", maxLen))
	case strings.ContainsFunc(s, unicode.IsControl):
		f.add(path, "must not contain control characters")
	}
}

func (f *fieldErrors) count(path string, n, minN, maxN int, noun string) {
	switch {
	case n < minN:
		f.add(path, fmt.Sprintf("must have at least %d %s", minN, noun))
	case n > maxN:
		f.add(path, fmt.Sprintf("must have at most %d %ss", maxN, noun))
	}
}

// err returns VALIDATION_FAILED with details.fields, plus
// details.omitted_fields when the cap was reached, or nil.
func (f *fieldErrors) err() error {
	if len(f.fields) == 0 {
		return nil
	}
	details := map[string]any{"fields": f.fields}
	if f.omitted > 0 {
		details["omitted_fields"] = f.omitted
	}
	return apperr.ErrValidation.
		WithMessage("The venue layout is not valid.").
		WithDetails(details)
}
