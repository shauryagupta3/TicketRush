package events

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shauryagupta3/TicketRush/backend/internal/events/eventsdb"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// Defaults for the waiting room of a new event (docs/spec.md 6.3). They only
// matter for high-demand events but are stored for every event, so turning
// high_demand on later needs no other change.
const (
	DefaultAdmissionRate = 20
	DefaultAdmissionCap  = 1000
)

// SeatAvailability tells whether events are sold out (every seat SOLD). The
// inventory module owns the seats and implements it (step 09); the events
// module only needs this one question for the SOLD_OUT sale state.
type SeatAvailability interface {
	// SoldOut reports, for each of eventIDs, whether every seat is sold.
	// Events missing from the map are not sold out.
	SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

// Venue is the part of an event's venue shown with the event.
type Venue struct {
	ID   uuid.UUID
	Name string
	City string
}

// Summary is an event as it appears in lists.
type Summary struct {
	ID          uuid.UUID
	Title       string
	Category    string
	StartsAt    time.Time
	SaleOpensAt time.Time
	Status      Status
	SaleState   SaleState
	HighDemand  bool
	Venue       Venue
	// PriceFromPaise is the cheapest tier's price, nil before tiers are set.
	PriceFromPaise *int64
}

func (s Summary) window() SaleWindow {
	return SaleWindow{Status: s.Status, HighDemand: s.HighDemand, SaleOpensAt: s.SaleOpensAt, StartsAt: s.StartsAt}
}

// Tier is a price tier of an event.
type Tier struct {
	ID         uuid.UUID
	Name       string
	PricePaise int64
	Color      string
	SortOrder  int
}

// SectionTier says at which tier a venue section is sold.
type SectionTier struct {
	SectionID   uuid.UUID
	SectionName string
	TierID      uuid.UUID
}

// Detail is one event with everything the event page and the organizer
// screens show.
type Detail struct {
	Summary
	Description   string
	AdmissionRate int
	AdmissionCap  int
	OrganizerID   uuid.UUID
	// SeatTotal is set when the event is published.
	SeatTotal *int
	// Tiers are in sort order.
	Tiers []Tier
	// SectionTiers are in the venue's section order.
	SectionTiers []SectionTier
	PublishedAt  *time.Time
	CancelledAt  *time.Time
	CreatedAt    time.Time
	// ServerTime is the database clock the sale state was derived at.
	ServerTime time.Time
}

// Page is one page of a list. NextCursor is empty on the last page.
type Page struct {
	Items      []Summary
	NextCursor string
}

// NewEvent is the input of Create. Nil optional fields take their defaults.
type NewEvent struct {
	VenueID       uuid.UUID
	Title         string
	Description   string
	Category      string
	StartsAt      time.Time
	SaleOpensAt   time.Time
	HighDemand    *bool
	AdmissionRate *int
	AdmissionCap  *int
}

// EventChanges is the input of Update: only non-nil fields change.
type EventChanges struct {
	Title         *string
	Description   *string
	Category      *string
	StartsAt      *time.Time
	SaleOpensAt   *time.Time
	HighDemand    *bool
	AdmissionRate *int
	AdmissionCap  *int
}

// onlyAdmission reports whether nothing but the admission rate and cap
// change: the only edits allowed after publishing (docs/spec.md 5.5).
func (c EventChanges) onlyAdmission() bool {
	return c.Title == nil && c.Description == nil && c.Category == nil &&
		c.StartsAt == nil && c.SaleOpensAt == nil && c.HighDemand == nil
}

// TierInput is one tier in a SetTiers request.
type TierInput struct {
	Name       string
	PricePaise int64
	Color      string
}

// SectionInput maps one venue section to a tier, named as in the request.
type SectionInput struct {
	SectionID uuid.UUID
	Tier      string
}

// TiersInput is the input of SetTiers: the complete new tiers and mapping.
type TiersInput struct {
	Tiers    []TierInput
	Sections []SectionInput
}

// SearchFilter is the input of Search. Nil filters are not applied.
type SearchFilter struct {
	City     *string
	Category *string
	From     *time.Time
	To       *time.Time
	// Query is matched case-insensitively anywhere in the title.
	Query  *string
	Cursor string
	Limit  int
}

// Service holds the events business rules: drafts, editing, tiers, and the
// public and organizer views with the derived sale state.
type Service struct {
	db     *db.DB
	seats  SeatAvailability
	logger *slog.Logger
}

// NewService wires the service. seats may be nil until the inventory module
// provides it; events are then never reported SOLD_OUT.
func NewService(database *db.DB, seats SeatAvailability, logger *slog.Logger) *Service {
	return &Service{db: database, seats: seats, logger: logger}
}

// ---------- create and change ----------

// Create stores a draft event owned by the caller (an organizer or admin).
func (s *Service) Create(ctx context.Context, in NewEvent) (Detail, error) {
	p, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Detail{}, err
	}

	q := eventsdb.New(s.db.Pool)
	// The schedule is judged by the database clock (spec 7.4).
	now, err := q.DatabaseNow(ctx)
	if err != nil {
		return Detail{}, fmt.Errorf("read database clock: %w", err)
	}
	title := strings.TrimSpace(in.Title)
	fields := scheduleErrors(in.StartsAt, in.SaleOpensAt, now)
	if title == "" {
		fields["title"] = "must not be blank"
	}
	if len(fields) > 0 {
		return Detail{}, apperr.FieldErrors(fields)
	}

	id, err := q.CreateEvent(ctx, eventsdb.CreateEventParams{
		VenueID:       in.VenueID,
		OrganizerID:   p.UserID,
		Title:         title,
		Description:   in.Description,
		Category:      in.Category,
		StartsAt:      in.StartsAt,
		SaleOpensAt:   in.SaleOpensAt,
		HighDemand:    valueOr(in.HighDemand, false),
		AdmissionRate: int32Of(valueOr(in.AdmissionRate, DefaultAdmissionRate)),
		AdmissionCap:  int32Of(valueOr(in.AdmissionCap, DefaultAdmissionCap)),
	})
	if err != nil {
		return Detail{}, eventWriteError(err, "create event")
	}
	s.logger.InfoContext(ctx, "event created",
		slog.String("event_id", id.String()),
		slog.String(logging.KeyUserID, p.UserID.String()))
	return s.Detail(ctx, id)
}

// Update changes an event (the owner or an admin). A draft can change every
// field, as long as it still starts in the future and its sale opens before
// it starts. A published event can only change its admission rate and cap;
// a cancelled event nothing (EVENT_NOT_EDITABLE).
//
// The event row is locked for the whole change, so two concurrent edits run
// one after the other: the second merges its fields into the first's result
// and is validated against it (no lost updates, no invalid combination).
func (s *Service) Update(ctx context.Context, id uuid.UUID, ch EventChanges) (Detail, error) {
	p, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Detail{}, err
	}
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := eventsdb.New(tx)
		row, err := lockOwnEvent(ctx, q, p, id)
		if err != nil {
			return err
		}
		switch Status(row.Status) {
		case StatusDraft:
			return updateDraft(ctx, q, row, ch)
		case StatusPublished:
			if !ch.onlyAdmission() {
				return ErrEventNotEditable.WithMessage("A published event can only change its admission rate and cap.")
			}
			return updateAdmission(ctx, q, row, ch)
		default:
			return ErrEventNotEditable.WithMessage("A cancelled event cannot be changed.")
		}
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Detail(ctx, id)
}

func updateDraft(ctx context.Context, q *eventsdb.Queries, row eventsdb.LockEventRow, ch EventChanges) error {
	next := eventsdb.UpdateDraftEventParams{
		ID:            row.ID,
		Title:         strings.TrimSpace(valueOr(ch.Title, row.Title)),
		Description:   valueOr(ch.Description, row.Description),
		Category:      valueOr(ch.Category, row.Category),
		StartsAt:      valueOr(ch.StartsAt, row.StartsAt),
		SaleOpensAt:   valueOr(ch.SaleOpensAt, row.SaleOpensAt),
		HighDemand:    valueOr(ch.HighDemand, row.HighDemand),
		AdmissionRate: row.AdmissionRate,
		AdmissionCap:  row.AdmissionCap,
	}
	if ch.AdmissionRate != nil {
		next.AdmissionRate = int32Of(*ch.AdmissionRate)
	}
	if ch.AdmissionCap != nil {
		next.AdmissionCap = int32Of(*ch.AdmissionCap)
	}

	// The resulting schedule must be valid, whichever fields changed: an
	// edit of the title alone is refused once the start time has passed.
	fields := scheduleErrors(next.StartsAt, next.SaleOpensAt, row.DbNow)
	if next.Title == "" {
		fields["title"] = "must not be blank"
	}
	if len(fields) > 0 {
		return apperr.FieldErrors(fields)
	}

	n, err := q.UpdateDraftEvent(ctx, next)
	if err != nil {
		return eventWriteError(err, "update draft")
	}
	if n != 1 {
		// Impossible while the row is locked and was a draft.
		return fmt.Errorf("update draft %s: %d rows changed", row.ID, n)
	}
	return nil
}

func updateAdmission(ctx context.Context, q *eventsdb.Queries, row eventsdb.LockEventRow, ch EventChanges) error {
	next := eventsdb.UpdateEventAdmissionParams{ID: row.ID, AdmissionRate: row.AdmissionRate, AdmissionCap: row.AdmissionCap}
	if ch.AdmissionRate != nil {
		next.AdmissionRate = int32Of(*ch.AdmissionRate)
	}
	if ch.AdmissionCap != nil {
		next.AdmissionCap = int32Of(*ch.AdmissionCap)
	}
	n, err := q.UpdateEventAdmission(ctx, next)
	if err != nil {
		return eventWriteError(err, "update admission")
	}
	if n != 1 {
		return fmt.Errorf("update admission %s: %d rows changed", row.ID, n)
	}
	return nil
}

// SetTiers replaces all tiers of a draft and the whole section mapping in
// one transaction: readers see either the old set or the new one, never a
// mix, and a failure leaves the old set in place.
func (s *Service) SetTiers(ctx context.Context, id uuid.UUID, in TiersInput) (Detail, error) {
	p, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Detail{}, err
	}
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := eventsdb.New(tx)
		row, err := lockOwnEvent(ctx, q, p, id)
		if err != nil {
			return err
		}
		if Status(row.Status) != StatusDraft {
			return ErrEventNotEditable.WithMessage("Tiers can only be changed while the event is a draft.")
		}

		plan, fields := planTiers(in)
		if err := checkSectionsInVenue(ctx, q, row.VenueID, in.Sections, fields); err != nil {
			return err
		}
		if len(fields) > 0 {
			return apperr.FieldErrors(fields)
		}
		return replaceTiers(ctx, q, id, plan)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Detail(ctx, id)
}

// tierPlan is a validated TiersInput, ready to insert.
type tierPlan struct {
	names       []string
	prices      []int64
	colors      []string
	sortOrders  []int32
	sectionIDs  []uuid.UUID
	sectionTier []string // lower-cased tier name per section
}

// planTiers checks the rules the OpenAPI schema cannot express and returns
// the rows to insert. Field keys follow the request body's JSON paths
// (tiers.1.name, sections.0.tier), like the request validator's.
//
//   - Tier names are trimmed and unique regardless of letter case.
//   - Each section appears once.
//   - Each section names a tier of the same request (letter case ignored).
func planTiers(in TiersInput) (tierPlan, map[string]string) {
	fields := map[string]string{}
	var plan tierPlan
	tierIndex := make(map[string]int, len(in.Tiers))
	for i, t := range in.Tiers {
		name := strings.TrimSpace(t.Name)
		key := strings.ToLower(name)
		switch _, dup := tierIndex[key]; {
		case name == "":
			fields["tiers."+strconv.Itoa(i)+".name"] = "must not be blank"
		case dup:
			fields["tiers."+strconv.Itoa(i)+".name"] = "is the name of another tier"
		default:
			tierIndex[key] = i
		}
		plan.names = append(plan.names, name)
		plan.prices = append(plan.prices, t.PricePaise)
		plan.colors = append(plan.colors, t.Color)
		plan.sortOrders = append(plan.sortOrders, int32Of(i))
	}

	seen := make(map[uuid.UUID]bool, len(in.Sections))
	for i, sec := range in.Sections {
		prefix := "sections." + strconv.Itoa(i)
		if seen[sec.SectionID] {
			fields[prefix+".section_id"] = "is listed more than once"
		}
		seen[sec.SectionID] = true
		key := strings.ToLower(strings.TrimSpace(sec.Tier))
		if _, ok := tierIndex[key]; !ok {
			fields[prefix+".tier"] = "does not name a tier in this request"
		}
		plan.sectionIDs = append(plan.sectionIDs, sec.SectionID)
		plan.sectionTier = append(plan.sectionTier, key)
	}
	return plan, fields
}

// checkSectionsInVenue adds a field error for every section that does not
// belong to the event's venue. venue_sections is read, never written
// (docs/modules/events.md, read-only exception). The venue of an event and
// the sections of a venue never change, so the answer cannot go stale.
func checkSectionsInVenue(ctx context.Context, q *eventsdb.Queries, venueID uuid.UUID, sections []SectionInput, fields map[string]string) error {
	ids := make([]uuid.UUID, 0, len(sections))
	for _, sec := range sections {
		ids = append(ids, sec.SectionID)
	}
	found, err := q.ListVenueSectionIDs(ctx, eventsdb.ListVenueSectionIDsParams{VenueID: venueID, Ids: ids})
	if err != nil {
		return fmt.Errorf("check venue sections: %w", err)
	}
	for i, sec := range sections {
		key := "sections." + strconv.Itoa(i) + ".section_id"
		if _, already := fields[key]; !already && !slices.Contains(found, sec.SectionID) {
			fields[key] = "is not a section of this event's venue"
		}
	}
	return nil
}

// replaceTiers deletes the old tiers and mapping and inserts the new ones.
// It runs inside the caller's transaction.
func replaceTiers(ctx context.Context, q *eventsdb.Queries, eventID uuid.UUID, plan tierPlan) error {
	if err := q.DeleteSectionTiers(ctx, eventID); err != nil {
		return fmt.Errorf("delete section tiers: %w", err)
	}
	if err := q.DeletePriceTiers(ctx, eventID); err != nil {
		return fmt.Errorf("delete tiers: %w", err)
	}
	inserted, err := q.InsertPriceTiers(ctx, eventsdb.InsertPriceTiersParams{
		EventID:     eventID,
		Names:       plan.names,
		PricesPaise: plan.prices,
		Colors:      plan.colors,
		SortOrders:  plan.sortOrders,
	})
	if err != nil {
		return tierWriteError(err)
	}
	idByName := make(map[string]uuid.UUID, len(inserted))
	for _, t := range inserted {
		idByName[strings.ToLower(t.Name)] = t.ID
	}
	tierIDs := make([]uuid.UUID, len(plan.sectionTier))
	for i, name := range plan.sectionTier {
		tierIDs[i] = idByName[name]
	}
	if err := q.InsertSectionTiers(ctx, eventsdb.InsertSectionTiersParams{
		EventID:      eventID,
		SectionIds:   plan.sectionIDs,
		PriceTierIds: tierIDs,
	}); err != nil {
		return tierWriteError(err)
	}
	return nil
}

// lockOwnEvent locks the event row and checks that the caller may change it.
func lockOwnEvent(ctx context.Context, q *eventsdb.Queries, p identity.Principal, id uuid.UUID) (eventsdb.LockEventRow, error) {
	row, err := q.LockEvent(ctx, id)
	if db.IsNoRows(err) {
		return row, ErrEventNotFound
	}
	if err != nil {
		return row, fmt.Errorf("lock event %s: %w", id, err)
	}
	return row, checkOwner(p, row.OrganizerID)
}

// checkOwner allows the event's organizer and every admin.
func checkOwner(p identity.Principal, organizerID uuid.UUID) error {
	if p.Role == identity.RoleAdmin || p.UserID == organizerID {
		return nil
	}
	return ErrNotEventOwner
}

// scheduleErrors checks the times of an event against the database clock:
// it must start in the future, and its sale must open before it starts
// (also enforced by events_sale_before_start_check).
func scheduleErrors(startsAt, saleOpensAt, now time.Time) map[string]string {
	fields := map[string]string{}
	if !startsAt.After(now) {
		fields["starts_at"] = "must be in the future"
	}
	if !saleOpensAt.Before(startsAt) {
		fields["sale_opens_at"] = "must be before starts_at"
	}
	return fields
}

// eventWriteError turns a constraint violation on events into the field
// error the service checks should have caught first, so a gap between the
// Go checks and the schema still answers 400, not 500.
func eventWriteError(err error, action string) error {
	switch {
	case db.IsForeignKeyViolation(err, "events_venue_id_fkey"):
		return apperr.FieldErrors(map[string]string{"venue_id": "is not a known venue"})
	case db.IsCheckViolation(err, "events_sale_before_start_check"):
		return apperr.FieldErrors(map[string]string{"sale_opens_at": "must be before starts_at"})
	case db.IsCheckViolation(err, "events_title_check"):
		return apperr.FieldErrors(map[string]string{"title": "must be 1 to 200 characters"})
	case db.IsCheckViolation(err, "events_description_check"):
		return apperr.FieldErrors(map[string]string{"description": "must be at most 5000 characters"})
	case db.IsCheckViolation(err, "events_category_check"):
		return apperr.FieldErrors(map[string]string{"category": "is not a known category"})
	case db.IsCheckViolation(err, "events_admission_rate_check"):
		return apperr.FieldErrors(map[string]string{"admission_rate": "must be between 1 and 1000"})
	case db.IsCheckViolation(err, "events_admission_cap_check"):
		return apperr.FieldErrors(map[string]string{"admission_cap": "must be between 1 and 100000"})
	}
	return fmt.Errorf("%s: %w", action, err)
}

// tierWriteError does the same for price_tiers. The tiers are inserted in
// one statement, so the failing tier is not known: the error names the list.
func tierWriteError(err error) error {
	switch {
	case db.IsCheckViolation(err, "price_tiers_price_paise_check"):
		return apperr.FieldErrors(map[string]string{"tiers": "every price must be positive"})
	case db.IsCheckViolation(err, "price_tiers_color_check"):
		return apperr.FieldErrors(map[string]string{"tiers": "every color must look like #a1b2c3"})
	case db.IsCheckViolation(err, "price_tiers_name_check"):
		return apperr.FieldErrors(map[string]string{"tiers": "every name must be 1 to 50 characters"})
	case db.IsUniqueViolation(err, "price_tiers_event_id_name_key"):
		return apperr.FieldErrors(map[string]string{"tiers": "tier names must be unique"})
	}
	return fmt.Errorf("insert tiers: %w", err)
}

// ---------- read ----------

// Get returns a published or cancelled event for anyone. Drafts are not
// public: they answer NOT_FOUND, as if they did not exist.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Detail, error) {
	d, err := s.Detail(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if d.Status == StatusDraft {
		return Detail{}, ErrEventNotFound
	}
	return d, nil
}

// GetOwn returns any event, drafts included, to its organizer or an admin.
func (s *Service) GetOwn(ctx context.Context, id uuid.UUID) (Detail, error) {
	p, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Detail{}, err
	}
	d, err := s.Detail(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if err := checkOwner(p, d.OrganizerID); err != nil {
		return Detail{}, err
	}
	return d, nil
}

// Detail returns any event, drafts included, without checking who asks.
// Callers check access themselves (publishing, step 09, checks ownership
// under its own lock).
func (s *Service) Detail(ctx context.Context, id uuid.UUID) (Detail, error) {
	q := eventsdb.New(s.db.Pool)
	row, err := q.GetEvent(ctx, id)
	if db.IsNoRows(err) {
		return Detail{}, ErrEventNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("get event %s: %w", id, err)
	}
	tierRows, err := q.ListEventTiers(ctx, id)
	if err != nil {
		return Detail{}, fmt.Errorf("list tiers of %s: %w", id, err)
	}

	d := Detail{
		Summary: Summary{
			ID:          row.ID,
			Title:       row.Title,
			Category:    row.Category,
			StartsAt:    row.StartsAt,
			SaleOpensAt: row.SaleOpensAt,
			Status:      Status(row.Status),
			HighDemand:  row.HighDemand,
			Venue:       Venue{ID: row.VenueID, Name: row.VenueName, City: row.VenueCity},
		},
		Description:   row.Description,
		AdmissionRate: int(row.AdmissionRate),
		AdmissionCap:  int(row.AdmissionCap),
		OrganizerID:   row.OrganizerID,
		PublishedAt:   row.PublishedAt,
		CancelledAt:   row.CancelledAt,
		CreatedAt:     row.CreatedAt,
		ServerTime:    row.DbNow,
	}
	if row.SeatTotal != nil {
		n := int(*row.SeatTotal)
		d.SeatTotal = &n
	}
	d.Tiers, d.SectionTiers = groupTiers(tierRows)
	for _, t := range d.Tiers {
		if d.PriceFromPaise == nil || t.PricePaise < *d.PriceFromPaise {
			d.PriceFromPaise = &t.PricePaise
		}
	}

	items := []Summary{d.Summary}
	if err := s.applySaleStates(ctx, items, row.DbNow); err != nil {
		return Detail{}, err
	}
	d.Summary = items[0]
	return d, nil
}

// groupTiers turns the joined tier × section rows into the tier list (in
// sort order) and the mapping (in the venue's section order).
func groupTiers(rows []eventsdb.ListEventTiersRow) ([]Tier, []SectionTier) {
	tiers := []Tier{}
	type mapped struct {
		SectionTier
		order int32
	}
	var sections []mapped
	for _, r := range rows {
		if len(tiers) == 0 || tiers[len(tiers)-1].ID != r.ID {
			tiers = append(tiers, Tier{ID: r.ID, Name: r.Name, PricePaise: r.PricePaise, Color: r.Color, SortOrder: int(r.SortOrder)})
		}
		if r.SectionID != nil {
			sections = append(sections, mapped{
				SectionTier: SectionTier{SectionID: *r.SectionID, SectionName: valueOr(r.SectionName, ""), TierID: r.ID},
				order:       valueOr(r.SectionSortOrder, 0),
			})
		}
	}
	slices.SortStableFunc(sections, func(a, b mapped) int { return int(a.order - b.order) })
	out := make([]SectionTier, len(sections))
	for i, m := range sections {
		out[i] = m.SectionTier
	}
	return tiers, out
}

// Search lists published and cancelled events that have not started yet,
// soonest first (docs/spec.md 16.2, GET /events).
func (s *Service) Search(ctx context.Context, f SearchFilter) (Page, error) {
	size := pageSize(f.Limit)
	params := eventsdb.ListPublicEventsParams{
		City:         f.City,
		Category:     f.Category,
		StartsFrom:   f.From,
		StartsBefore: f.To,
		// One more than the page: if it comes back, there is a next page.
		PageLimit: int32Of(size + 1),
	}
	if f.Query != nil {
		if words := strings.TrimSpace(*f.Query); words != "" {
			pattern := "%" + escapeLike(words) + "%"
			params.TitlePattern = &pattern
		}
	}
	if f.Cursor != "" {
		c, err := decodeCursor(cursorPublic, f.Cursor)
		if err != nil {
			return Page{}, err
		}
		params.AfterStartsAt, params.AfterID = &c.Time, &c.ID
	}

	rows, err := eventsdb.New(s.db.Pool).ListPublicEvents(ctx, params)
	if err != nil {
		return Page{}, fmt.Errorf("search events: %w", err)
	}
	more := len(rows) > size
	rows = rows[:min(len(rows), size)]

	items := make([]Summary, len(rows))
	for i, r := range rows {
		items[i] = summaryOf(r.ID, r.Title, r.Category, r.StartsAt, r.SaleOpensAt, r.Status, r.HighDemand,
			Venue{ID: r.VenueID, Name: r.VenueName, City: r.VenueCity}, r.PriceFromPaise)
	}
	page := Page{Items: items}
	if len(rows) == 0 {
		return page, nil
	}
	if err := s.applySaleStates(ctx, items, rows[0].DbNow); err != nil {
		return Page{}, err
	}
	if more {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(cursorPublic, last.StartsAt, last.ID)
	}
	return page, nil
}

// ListOwn lists the caller's events, drafts included, newest first. Admins
// see every organizer's events.
func (s *Service) ListOwn(ctx context.Context, cursorParam string, limit int) (Page, error) {
	p, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Page{}, err
	}
	size := pageSize(limit)
	params := eventsdb.ListOrgEventsParams{PageLimit: int32Of(size + 1)}
	if p.Role != identity.RoleAdmin {
		params.OrganizerID = &p.UserID
	}
	if cursorParam != "" {
		c, err := decodeCursor(cursorOrg, cursorParam)
		if err != nil {
			return Page{}, err
		}
		params.BeforeCreatedAt, params.BeforeID = &c.Time, &c.ID
	}

	rows, err := eventsdb.New(s.db.Pool).ListOrgEvents(ctx, params)
	if err != nil {
		return Page{}, fmt.Errorf("list organizer events: %w", err)
	}
	more := len(rows) > size
	rows = rows[:min(len(rows), size)]

	items := make([]Summary, len(rows))
	for i, r := range rows {
		items[i] = summaryOf(r.ID, r.Title, r.Category, r.StartsAt, r.SaleOpensAt, r.Status, r.HighDemand,
			Venue{ID: r.VenueID, Name: r.VenueName, City: r.VenueCity}, r.PriceFromPaise)
	}
	page := Page{Items: items}
	if len(rows) == 0 {
		return page, nil
	}
	if err := s.applySaleStates(ctx, items, rows[0].DbNow); err != nil {
		return Page{}, err
	}
	if more {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(cursorOrg, last.CreatedAt, last.ID)
	}
	return page, nil
}

// applySaleStates sets the sale state of every item at now (the database
// clock of the query that read them). Only events whose sale is open can be
// SOLD_OUT, so only those are looked up in SeatAvailability.
func (s *Service) applySaleStates(ctx context.Context, items []Summary, now time.Time) error {
	var open []uuid.UUID
	for _, it := range items {
		if saleOpen(it.window(), now) {
			open = append(open, it.ID)
		}
	}
	soldOut := map[uuid.UUID]bool{}
	if len(open) > 0 && s.seats != nil {
		m, err := s.seats.SoldOut(ctx, open)
		if err != nil {
			return fmt.Errorf("check sold out: %w", err)
		}
		soldOut = m
	}
	for i := range items {
		items[i].SaleState = SaleStateAt(items[i].window(), now, soldOut[items[i].ID])
	}
	return nil
}

func summaryOf(id uuid.UUID, title, category string, startsAt, saleOpensAt time.Time, status string, highDemand bool, venue Venue, priceFrom int64) Summary {
	s := Summary{
		ID:          id,
		Title:       title,
		Category:    category,
		StartsAt:    startsAt,
		SaleOpensAt: saleOpensAt,
		Status:      Status(status),
		HighDemand:  highDemand,
		Venue:       venue,
	}
	// The queries answer 0 for "no tiers" (prices are always > 0).
	if priceFrom > 0 {
		s.PriceFromPaise = &priceFrom
	}
	return s
}

// escapeLike makes user text match literally inside an ILIKE pattern whose
// escape character is backslash: %, _ and \ lose their special meaning.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// valueOr returns *p, or def when p is nil.
func valueOr[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// int32Of converts a value already bounded by the API schema or a page size
// (all far below 2^31) to the database's integer type.
func int32Of(n int) int32 {
	return int32(n) //nolint:gosec // callers pass schema-bounded values (≤ 100000) or indexes of ≤ 100 items
}
