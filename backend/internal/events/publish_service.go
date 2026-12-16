package events

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shauryagupta3/TicketRush/backend/internal/events/publishdb"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
)

// Stored event statuses this file cares about (docs/spec.md 5.5).
const (
	publishFromStatus      = "DRAFT"
	publishedStatus        = "PUBLISHED"
	publishCancelledStatus = "CANCELLED"
)

// publishStatementTimeout replaces the pool's statement_timeout (5 s for
// the api) for the statements of a publish transaction: the seat insert
// runs three foreign-key checks per seat, which for 20,000 seats took about
// 3 s on a developer machine (ADR-0016). Publishing happens once per event,
// so a slow publish is acceptable; a failing one is not.
const publishStatementTimeout = 30 * time.Second

// seatMapFormat is part of every seat map ETag. Bump it when the JSON of
// the seat map changes shape, so clients holding a cached copy (up to a day,
// see the handler) fetch the new form instead of getting 304.
const seatMapFormat = 1

// PublishService publishes drafts and serves the seat map of published
// events. It is separate from Service (the rest of the events module) only
// because the two were built in parallel; they may be merged.
type PublishService struct {
	db     *db.DB
	logger *slog.Logger
}

// NewPublishService wires the service.
func NewPublishService(database *db.DB, logger *slog.Logger) *PublishService {
	return &PublishService{db: database, logger: logger}
}

// Published describes a successful publish.
type Published struct {
	EventID uuid.UUID
	// Seats is the number of seats created (the event's seat_total).
	Seats int
}

// Publish turns a draft into a published event and creates its seats
// (docs/spec.md 8.10), all in one transaction:
//
//  1. lock the event row (lock order position 3, spec 7.2), so concurrent
//     publishes of the same event run one after the other and the second
//     sees PUBLISHED;
//  2. check the caller (owner or admin), the status (DRAFT), the start time
//     (future, by the database clock), and that every section of the venue
//     has a tier;
//  3. insert every seat with one INSERT ... SELECT;
//  4. set status PUBLISHED, seat_total and published_at.
//
// Any failure rolls everything back: there is never a published event
// without seats, nor seats of a draft.
func (s *PublishService) Publish(ctx context.Context, eventID uuid.UUID) (Published, error) {
	caller, err := identity.Require(ctx, identity.RoleOrganizer, identity.RoleAdmin)
	if err != nil {
		return Published{}, err
	}

	start := time.Now()
	var seats int32
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := publishdb.New(tx)
		event, err := q.LockEventForPublish(ctx, eventID)
		if db.IsNoRows(err) {
			return ErrPublishEventNotFound
		}
		if err != nil {
			return fmt.Errorf("lock event: %w", err)
		}
		if caller.Role != identity.RoleAdmin && event.OrganizerID != caller.UserID {
			return apperr.ErrForbidden.WithMessage("Only the event's organizer or an admin can publish it.")
		}
		if event.Status != publishFromStatus {
			return ErrPublishNotDraft
		}
		if !event.StartsInFuture {
			return ErrPublishEventStarted
		}

		unmapped, err := q.ListUnmappedSections(ctx, publishdb.ListUnmappedSectionsParams{VenueID: event.VenueID, EventID: event.ID})
		if err != nil {
			return fmt.Errorf("list unmapped sections: %w", err)
		}
		if len(unmapped) > 0 {
			return ErrEventNotPublishable.WithDetails(map[string]any{"sections": unmapped})
		}
		tiers, err := q.CountEventTiers(ctx, event.ID)
		if err != nil {
			return fmt.Errorf("count tiers: %w", err)
		}
		if tiers == 0 {
			// Only reachable for a venue without sections; with sections,
			// the mapping check above already needs a tier for each.
			return ErrPublishNoTiers
		}

		want, err := q.GetVenueSeatCount(ctx, event.VenueID)
		if err != nil {
			return fmt.Errorf("venue seat count: %w", err)
		}
		if err := q.SetPublishStatementTimeout(ctx, strconv.FormatInt(publishStatementTimeout.Milliseconds(), 10)+"ms"); err != nil {
			return fmt.Errorf("set statement timeout: %w", err)
		}
		inserted, err := q.InsertEventSeats(ctx, publishdb.InsertEventSeatsParams{EventID: event.ID, VenueID: event.VenueID})
		if err != nil {
			return fmt.Errorf("insert seats: %w", err)
		}
		// Every venue seat must become an event seat. Fewer means a
		// section lost its tier after the check above (a tiers change
		// that did not lock the event) or the venue's seat_count is wrong;
		// either way, publishing part of the venue would be worse than
		// failing.
		if inserted != int64(want) {
			return fmt.Errorf("created %d seats but the venue has %d", inserted, want)
		}
		updated, err := q.MarkEventPublished(ctx, publishdb.MarkEventPublishedParams{ID: event.ID, SeatTotal: want})
		if err != nil {
			return fmt.Errorf("mark published: %w", err)
		}
		if updated != 1 {
			// Cannot happen while we hold the row lock and checked the
			// same conditions; fail loudly if it ever does.
			return fmt.Errorf("event %s was not a publishable draft at update time", event.ID)
		}
		seats = want
		return nil
	})
	if err != nil {
		return Published{}, err
	}
	s.logger.InfoContext(ctx, "event published",
		slog.String("event_id", eventID.String()),
		slog.Int("seats", int(seats)),
		slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000))
	return Published{EventID: eventID, Seats: int(seats)}, nil
}

// SeatMapTier is a price tier as the seat map shows it.
type SeatMapTier struct {
	ID         uuid.UUID
	Name       string
	PricePaise int64
	Color      string
	SortOrder  int
}

// SeatMap says which tier each seat of a published event is sold at. It
// never changes after publishing.
type SeatMap struct {
	EventID uuid.UUID
	VenueID uuid.UUID
	// ETag identifies this seat map (strong: the content is fixed once the
	// event is published).
	ETag string
	// NotModified is true when the caller already has this seat map (its
	// ETag); Tiers and SeatTier are then empty.
	NotModified bool
	// Tiers in sort order.
	Tiers []SeatMapTier
	// SeatTier[i] is the index in Tiers of the seat with seat_idx i.
	SeatTier []int
}

// SeatMap returns the seat map of a published or cancelled event. Drafts
// and unknown events are ErrSeatMapNotFound.
//
// isCurrent, if not nil, is asked whether the caller already holds the
// seat map with a given ETag; if so, the seats are not read at all and the
// result has NotModified set. The ETag depends only on the event and its
// publication time, so it is known after one single-row query.
func (s *PublishService) SeatMap(ctx context.Context, eventID uuid.UUID, isCurrent func(etag string) bool) (SeatMap, error) {
	q := publishdb.New(s.db.Pool)
	event, err := q.GetSeatMapEvent(ctx, eventID)
	if db.IsNoRows(err) {
		return SeatMap{}, ErrSeatMapNotFound
	}
	if err != nil {
		return SeatMap{}, fmt.Errorf("read event: %w", err)
	}
	if (event.Status != publishedStatus && event.Status != publishCancelledStatus) || event.PublishedAt == nil {
		return SeatMap{}, ErrSeatMapNotFound
	}

	m := SeatMap{EventID: event.ID, VenueID: event.VenueID, ETag: seatMapETag(event.ID, *event.PublishedAt)}
	if isCurrent != nil && isCurrent(m.ETag) {
		m.NotModified = true
		return m, nil
	}

	tiers, err := q.ListEventTiers(ctx, event.ID)
	if err != nil {
		return SeatMap{}, fmt.Errorf("list tiers: %w", err)
	}
	index := make(map[uuid.UUID]int, len(tiers))
	m.Tiers = make([]SeatMapTier, len(tiers))
	for i, t := range tiers {
		index[t.ID] = i
		m.Tiers[i] = SeatMapTier{ID: t.ID, Name: t.Name, PricePaise: t.PricePaise, Color: t.Color, SortOrder: int(t.SortOrder)}
	}

	tierIDs, err := q.ListSeatTierIDs(ctx, event.ID)
	if err != nil {
		return SeatMap{}, fmt.Errorf("list seat tiers: %w", err)
	}
	m.SeatTier = make([]int, len(tierIDs))
	for i, id := range tierIDs {
		idx, ok := index[id]
		if !ok {
			// The foreign key event_seats_price_tier_fkey ties every seat
			// to a tier of the same event, so this means a broken database.
			return SeatMap{}, fmt.Errorf("seat %d of event %s has tier %s, which is not one of the event's tiers", i, event.ID, id)
		}
		m.SeatTier[i] = idx
	}
	return m, nil
}

// seatMapETag derives the seat map's strong ETag from what fixes its
// content: the event, the moment it was published (seats and tiers cannot
// change afterwards) and the response format. Hashed so it reveals nothing
// and has a fixed length.
func seatMapETag(eventID uuid.UUID, publishedAt time.Time) string {
	sum := sha256.Sum256([]byte("seatmap/" + strconv.Itoa(seatMapFormat) + "/" + eventID.String() + "/" + strconv.FormatInt(publishedAt.UnixMicro(), 10)))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}
