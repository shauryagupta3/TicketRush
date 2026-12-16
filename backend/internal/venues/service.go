package venues

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/venues/venuesdb"
)

// Venue is a venue with its sections, as other modules see it.
type Venue struct {
	ID        uuid.UUID
	Name      string
	City      string
	Address   string
	SeatCount int
	// Width and Height are the largest x and y coordinate + 1.
	Width     int
	Height    int
	CreatedAt time.Time
	// Sections in sort order.
	Sections []Section
}

// Section is one section of a venue.
type Section struct {
	ID        uuid.UUID
	Name      string
	SortOrder int
	SeatCount int
}

// Summary is a venue in a list.
type Summary struct {
	ID        uuid.UUID
	Name      string
	City      string
	Address   string
	SeatCount int
	CreatedAt time.Time
}

// Layout is everything needed to draw a venue's seat map. Element i of every
// Seat* slice describes the seat with seat_idx i.
type Layout struct {
	VenueID uuid.UUID
	Width   int
	Height  int
	// Sections holds section names in sort order; SeatSection indexes it.
	Sections    []string
	SeatSection []int
	SeatRow     []string
	SeatNumber  []int
	SeatX       []int
	SeatY       []int
}

// Service holds the venue rules: layout import and reads.
type Service struct {
	db     *db.DB
	logger *slog.Logger
}

// NewService wires the service.
func NewService(database *db.DB, logger *slog.Logger) *Service {
	return &Service{db: database, logger: logger}
}

// Import validates a layout and stores it (venue, sections, seats) in one
// transaction. Only organizers and admins may import; the caller is recorded
// as created_by.
func (s *Service) Import(ctx context.Context, in NewVenue) (Venue, error) {
	caller, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Venue{}, err
	}
	p, err := validate(in)
	if err != nil {
		return Venue{}, err
	}
	start := time.Now()
	v, err := s.insert(ctx, caller.UserID, p)
	if err != nil {
		return Venue{}, err
	}
	s.logger.InfoContext(ctx, "venue imported",
		slog.String("venue_id", v.ID.String()),
		slog.Int("seat_count", v.SeatCount),
		slog.Duration("duration", time.Since(start)))
	return v, nil
}

// insert writes a validated plan. Seats go in with COPY; everything commits
// or nothing does, so a failed import leaves no half venue behind.
func (s *Service) insert(ctx context.Context, createdBy uuid.UUID, p plan) (Venue, error) {
	v := Venue{
		Name:      p.name,
		City:      p.city,
		Address:   p.address,
		SeatCount: len(p.seats),
		Width:     p.width,
		Height:    p.height,
		Sections:  make([]Section, len(p.sections)),
	}
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := venuesdb.New(tx)
		row, err := q.InsertVenue(ctx, venuesdb.InsertVenueParams{
			Name:      p.name,
			City:      p.city,
			Address:   p.address,
			CreatedBy: createdBy,
			SeatCount: toInt32(len(p.seats)),
			Width:     toInt32(p.width),
			Height:    toInt32(p.height),
		})
		if db.IsForeignKeyViolation(err, "venues_created_by_fkey") {
			// A valid token for an account that no longer exists.
			return apperr.ErrUnauthenticated.WithCause(err)
		}
		if err != nil {
			return fmt.Errorf("insert venue: %w", err)
		}
		v.ID, v.CreatedAt = row.ID, row.CreatedAt

		names := make([]string, len(p.sections))
		for i, sec := range p.sections {
			names[i] = sec.name
		}
		sections, err := q.InsertSections(ctx, venuesdb.InsertSectionsParams{VenueID: v.ID, Names: names})
		if err != nil {
			return duplicateOr(err, "insert sections")
		}
		if len(sections) != len(p.sections) {
			return fmt.Errorf("insert sections: stored %d of %d", len(sections), len(p.sections))
		}
		for _, sec := range sections {
			i := int(sec.SortOrder)
			v.Sections[i] = Section{ID: sec.ID, Name: p.sections[i].name, SortOrder: i, SeatCount: p.sections[i].seatCount}
		}

		seats := make([]venuesdb.InsertSeatsParams, len(p.seats))
		for i, seat := range p.seats {
			seats[i] = venuesdb.InsertSeatsParams{
				VenueID:    v.ID,
				SectionID:  v.Sections[seat.section].ID,
				SeatIdx:    int32(i),
				RowLabel:   seat.row,
				SeatNumber: toInt32(seat.number),
				X:          toInt32(seat.x),
				Y:          toInt32(seat.y),
			}
		}
		n, err := q.InsertSeats(ctx, seats)
		if err != nil {
			return duplicateOr(err, "insert seats")
		}
		if n != int64(len(seats)) {
			return fmt.Errorf("insert seats: stored %d of %d", n, len(seats))
		}
		return nil
	})
	if err != nil {
		return Venue{}, err
	}
	return v, nil
}

// toInt32 converts a number that validate has already bounded (seat counts,
// numbers and coordinates are all far below 2^31). Reaching the panic means
// validate and insert disagree, a programming error.
func toInt32(n int) int32 {
	if n < math.MinInt32 || n > math.MaxInt32 {
		panic(fmt.Sprintf("venues: %d does not fit in int32", n))
	}
	return int32(n)
}

// duplicateOr turns a unique violation that validate should have prevented
// into VALIDATION_FAILED (the database is the last line of defence, spec
// conventions "constraints first") and wraps anything else.
func duplicateOr(err error, action string) error {
	switch {
	case db.IsUniqueViolation(err, "venue_sections_venue_id_name_key"):
		return apperr.ErrValidation.WithMessage("Two sections have the same name.").WithCause(err)
	case db.IsUniqueViolation(err, "venue_seats_section_row_number_key"):
		return apperr.ErrValidation.WithMessage("A seat appears twice in the same row of a section.").WithCause(err)
	}
	return fmt.Errorf("%s: %w", action, err)
}

// List returns every venue, newest first. Organizers and admins only.
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	if _, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin); err != nil {
		return nil, err
	}
	rows, err := venuesdb.New(s.db.Pool).ListVenues(ctx)
	if err != nil {
		return nil, fmt.Errorf("list venues: %w", err)
	}
	out := make([]Summary, len(rows))
	for i, r := range rows {
		out[i] = Summary{
			ID: r.ID, Name: r.Name, City: r.City, Address: r.Address,
			SeatCount: int(r.SeatCount), CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// Get returns a venue with its sections. Organizers and admins only.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Venue, error) {
	if _, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin); err != nil {
		return Venue{}, err
	}
	return s.Venue(ctx, id)
}

// Venue returns a venue with its sections in sort order, or ErrVenueNotFound.
// It checks no caller: other modules (events) use it internally and apply
// their own rules.
func (s *Service) Venue(ctx context.Context, id uuid.UUID) (Venue, error) {
	q := venuesdb.New(s.db.Pool)
	row, err := q.GetVenue(ctx, id)
	if db.IsNoRows(err) {
		return Venue{}, ErrVenueNotFound
	}
	if err != nil {
		return Venue{}, fmt.Errorf("get venue %s: %w", id, err)
	}
	// A separate statement is safe: a layout never changes after import.
	sections, err := q.ListSections(ctx, id)
	if err != nil {
		return Venue{}, fmt.Errorf("list sections of venue %s: %w", id, err)
	}
	v := Venue{
		ID: row.ID, Name: row.Name, City: row.City, Address: row.Address,
		SeatCount: int(row.SeatCount), Width: int(row.Width), Height: int(row.Height),
		CreatedAt: row.CreatedAt,
		Sections:  make([]Section, len(sections)),
	}
	for i, sec := range sections {
		v.Sections[i] = Section{ID: sec.ID, Name: sec.Name, SortOrder: int(sec.SortOrder), SeatCount: int(sec.SeatCount)}
	}
	return v, nil
}

// Layout returns the seat positions of a venue in seat_idx order. Public:
// anyone may look at a seat map.
func (s *Service) Layout(ctx context.Context, id uuid.UUID) (Layout, error) {
	q := venuesdb.New(s.db.Pool)
	row, err := q.GetVenue(ctx, id)
	if db.IsNoRows(err) {
		return Layout{}, ErrVenueNotFound
	}
	if err != nil {
		return Layout{}, fmt.Errorf("get venue %s: %w", id, err)
	}
	sections, err := q.ListSectionNames(ctx, id)
	if err != nil {
		return Layout{}, fmt.Errorf("list sections of venue %s: %w", id, err)
	}
	seats, err := q.ListLayoutSeats(ctx, id)
	if err != nil {
		return Layout{}, fmt.Errorf("list seats of venue %s: %w", id, err)
	}

	l := Layout{
		VenueID:     row.ID,
		Width:       int(row.Width),
		Height:      int(row.Height),
		Sections:    make([]string, len(sections)),
		SeatSection: make([]int, len(seats)),
		SeatRow:     make([]string, len(seats)),
		SeatNumber:  make([]int, len(seats)),
		SeatX:       make([]int, len(seats)),
		SeatY:       make([]int, len(seats)),
	}
	sectionIndex := make(map[uuid.UUID]int, len(sections))
	for i, sec := range sections {
		l.Sections[i] = sec.Name
		sectionIndex[sec.ID] = i
	}
	for i, seat := range seats {
		l.SeatSection[i] = sectionIndex[seat.SectionID]
		l.SeatRow[i] = seat.RowLabel
		l.SeatNumber[i] = int(seat.SeatNumber)
		l.SeatX[i] = int(seat.X)
		l.SeatY[i] = int(seat.Y)
	}
	return l, nil
}
