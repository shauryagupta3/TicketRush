package venues

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// grid builds a valid layout: sections side by side, each rows x perRow
// seats, every seat at its own position.
func grid(sections, rows, perRow int) NewVenue {
	v := NewVenue{Name: "Test Hall", City: "Pune", Address: "1 Main Road"}
	for s := range sections {
		sec := NewSection{Name: fmt.Sprintf("Section %d", s+1)}
		for r := range rows {
			row := NewRow{Label: rowLabel(r)}
			for n := range perRow {
				row.Seats = append(row.Seats, NewSeat{Number: n + 1, X: s*(perRow+2) + n, Y: r})
			}
			sec.Rows = append(sec.Rows, row)
		}
		v.Sections = append(v.Sections, sec)
	}
	return v
}

// rowLabel gives A..Z, then AA, AB, ...
func rowLabel(i int) string {
	if i < 26 {
		return string(rune('A' + i))
	}
	return rowLabel(i/26-1) + string(rune('A'+i%26))
}

// fieldsOf returns details.fields of a VALIDATION_FAILED error.
func fieldsOf(t *testing.T, err error) map[string]string {
	t.Helper()
	require.ErrorIs(t, err, apperr.ErrValidation)
	ae, ok := apperr.As(err)
	require.True(t, ok)
	fields, ok := ae.Details["fields"].(map[string]string)
	require.True(t, ok, "details: %v", ae.Details)
	return fields
}

func TestValidate_AcceptsAGoodLayout(t *testing.T) {
	in := grid(2, 3, 4)
	in.Name, in.City, in.Address = "  Test Hall ", " Pune", " 1 Main Road  "
	in.Sections[0].Name = " Floor "
	in.Sections[0].Rows[1].Label = " B "

	p, err := validate(in)
	require.NoError(t, err)

	assert.Equal(t, "Test Hall", p.name, "names are stored trimmed")
	assert.Equal(t, "Pune", p.city)
	assert.Equal(t, "1 Main Road", p.address)
	require.Len(t, p.sections, 2)
	assert.Equal(t, plannedSection{name: "Floor", seatCount: 12}, p.sections[0])
	assert.Equal(t, 12, p.sections[1].seatCount)
	require.Len(t, p.seats, 24)
	// seat_idx order: section by section, row by row, seat by seat.
	assert.Equal(t, plannedSeat{section: 0, row: "A", number: 1, x: 0, y: 0}, p.seats[0])
	assert.Equal(t, plannedSeat{section: 0, row: "B", number: 1, x: 0, y: 1}, p.seats[4])
	assert.Equal(t, plannedSeat{section: 1, row: "A", number: 1, x: 6, y: 0}, p.seats[12])
	assert.Equal(t, 10, p.width, "largest x (9) + 1")
	assert.Equal(t, 3, p.height, "largest y (2) + 1")
}

func TestValidate_AllowsARowSplitByAnAisle(t *testing.T) {
	in := grid(1, 1, 2)
	in.Sections[0].Rows = append(in.Sections[0].Rows, NewRow{Label: "A", Seats: []NewSeat{{Number: 3, X: 5, Y: 0}}})
	assert.NoError(t, Validate(in))
}

func TestValidate_SeatLimit(t *testing.T) {
	// 40 sections x 50 rows x 10 seats = 20,000 exactly.
	require.NoError(t, Validate(grid(40, 50, 10)), "exactly MaxSeats is allowed")

	over := grid(40, 50, 10)
	over.Sections[0].Rows[0].Seats = append(over.Sections[0].Rows[0].Seats, NewSeat{Number: 99, X: 9000, Y: 9000})
	fields := fieldsOf(t, Validate(over))
	assert.Equal(t, map[string]string{"sections": "must have at most 20000 seats in total, got 20001"}, fields)
}

func TestValidate_ReportsProblemsByJSONPath(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(v *NewVenue)
		field string
		msg   string
	}{
		{"blank name", func(v *NewVenue) { v.Name = "   " }, "name", "must not be empty"},
		{"blank city", func(v *NewVenue) { v.City = "" }, "city", "must not be empty"},
		{"long city", func(v *NewVenue) { v.City = strings.Repeat("é", 101) }, "city", "must be at most 100 characters"},
		{"control character", func(v *NewVenue) { v.Name = "Hall\x00 1" }, "name", "must not contain control characters"},
		{"long address", func(v *NewVenue) { v.Address = strings.Repeat("a", 501) }, "address", "must be at most 500 characters"},
		{"no sections", func(v *NewVenue) { v.Sections = nil }, "sections", "must have at least 1 section"},
		{"blank section name", func(v *NewVenue) { v.Sections[1].Name = " " }, "sections.1.name", "must not be empty"},
		{
			"section names differing only in case and spaces",
			func(v *NewVenue) { v.Sections[0].Name = "Floor"; v.Sections[1].Name = " FLOOR " },
			"sections.1.name", "duplicates the name of sections.0",
		},
		{"section without rows", func(v *NewVenue) { v.Sections[0].Rows = nil }, "sections.0.rows", "must have at least 1 row"},
		{"blank row label", func(v *NewVenue) { v.Sections[0].Rows[1].Label = "\t" }, "sections.0.rows.1.label", "must not be empty"},
		{"long row label", func(v *NewVenue) { v.Sections[0].Rows[1].Label = "ABCDEFGHIJK" }, "sections.0.rows.1.label", "must be at most 10 characters"},
		{"row without seats", func(v *NewVenue) { v.Sections[0].Rows[1].Seats = nil }, "sections.0.rows.1.seats", "must have at least 1 seat"},
		{
			"same seat twice in a row",
			func(v *NewVenue) { v.Sections[0].Rows[2].Seats[1].Number = 1 },
			"sections.0.rows.2.seats.1.number", `seat 1 in row "C" is already at sections.0.rows.2.seats.0`,
		},
		{
			"same row label and number in two rows of a section",
			func(v *NewVenue) { v.Sections[0].Rows[1].Label = "A" },
			"sections.0.rows.1.seats.0.number", `seat 1 in row "A" is already at sections.0.rows.0.seats.0`,
		},
		{
			"two seats at one position, across sections",
			func(v *NewVenue) { v.Sections[1].Rows[0].Seats[2].X, v.Sections[1].Rows[0].Seats[2].Y = 0, 0 },
			"sections.1.rows.0.seats.2", "position (0, 0) is already taken by sections.0.rows.0.seats.0",
		},
		{"seat number zero", func(v *NewVenue) { v.Sections[0].Rows[0].Seats[0].Number = 0 }, "sections.0.rows.0.seats.0.number", "must be between 1 and 10000"},
		{"negative x", func(v *NewVenue) { v.Sections[0].Rows[0].Seats[0].X = -1 }, "sections.0.rows.0.seats.0.x", "must be between 0 and 100000"},
		{"huge y", func(v *NewVenue) { v.Sections[0].Rows[0].Seats[0].Y = 100_001 }, "sections.0.rows.0.seats.0.y", "must be between 0 and 100000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := grid(2, 3, 4)
			tt.edit(&in)
			fields := fieldsOf(t, Validate(in))
			assert.Equal(t, tt.msg, fields[tt.field], "all fields: %v", fields)
		})
	}
}

func TestValidate_ExactlyAtTheLengthLimitsIsFine(t *testing.T) {
	in := grid(1, 1, 1)
	in.Name = strings.Repeat("n", maxNameLen)
	in.City = strings.Repeat("ü", maxCityLen) // characters, not bytes
	in.Address = ""
	in.Sections[0].Name = strings.Repeat("s", maxSectionNameLen)
	in.Sections[0].Rows[0].Label = strings.Repeat("r", maxRowLabelLen)
	assert.NoError(t, Validate(in))
}

func TestValidate_SameSeatInDifferentSectionsIsFine(t *testing.T) {
	in := grid(2, 1, 1) // both sections have seat A-1, at different positions
	assert.NoError(t, Validate(in))
}

func TestValidate_CapsTheNumberOfReportedFields(t *testing.T) {
	in := grid(1, 10, 20)
	for r := range in.Sections[0].Rows {
		for s := range in.Sections[0].Rows[r].Seats {
			in.Sections[0].Rows[r].Seats[s].X, in.Sections[0].Rows[r].Seats[s].Y = 0, 0
		}
	}
	err := Validate(in)
	fields := fieldsOf(t, err)
	assert.Len(t, fields, maxFieldErrors)
	ae, _ := apperr.As(err)
	assert.Equal(t, 199-maxFieldErrors, ae.Details["omitted_fields"], "199 seats collide with the first one")
}

// The limits are written twice: in the OpenAPI schema (checked for HTTP
// requests) and in validate (for the seed command). This keeps them equal.
func TestLimitsMatchTheOpenAPISpec(t *testing.T) {
	doc, err := apigen.GetSpec()
	require.NoError(t, err)
	schema := func(name string) map[string]any {
		s := doc.Components.Schemas[name]
		require.NotNil(t, s, name)
		out := map[string]any{}
		for prop, ref := range s.Value.Properties {
			v := ref.Value
			if v.MaxLength != nil {
				out[prop+".maxLength"] = int(*v.MaxLength)
			}
			if v.MaxItems != nil {
				out[prop+".maxItems"] = int(*v.MaxItems)
			}
			if v.Max != nil {
				out[prop+".maximum"] = int(*v.Max)
			}
			if v.Min != nil {
				out[prop+".minimum"] = int(*v.Min)
			}
		}
		return out
	}

	assert.Equal(t, map[string]any{
		"name.maxLength": maxNameLen, "city.maxLength": maxCityLen,
		"address.maxLength": maxAddressLen, "sections.maxItems": maxSections,
	}, schema("VenueImport"))
	assert.Equal(t, map[string]any{"name.maxLength": maxSectionNameLen, "rows.maxItems": maxRows}, schema("VenueImportSection"))
	assert.Equal(t, map[string]any{"label.maxLength": maxRowLabelLen, "seats.maxItems": maxSeatsPerRow}, schema("VenueImportRow"))
	assert.Equal(t, map[string]any{
		"number.minimum": 1, "number.maximum": maxSeatNumber,
		"x.minimum": 0, "x.maximum": maxCoordinate,
		"y.minimum": 0, "y.maximum": maxCoordinate,
	}, schema("VenueImportSeat"))
}

func TestRowLabel(t *testing.T) {
	assert.Equal(t, []string{"A", "Z", "AA", "AZ", "BA"}, []string{rowLabel(0), rowLabel(25), rowLabel(26), rowLabel(51), rowLabel(52)})
}
