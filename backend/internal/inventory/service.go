package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/inventory/inventorydb"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
)

// Event statuses whose seats are public (docs/spec.md 5.5): seats exist
// from publishing on, and a cancelled event still shows what was sold.
const (
	eventPublished = "PUBLISHED"
	eventCancelled = "CANCELLED"
)

// Service is the inventory module's business logic. So far it is the read
// side of event_seats: the status snapshot and sold-out checks. Holds and
// every seat status change arrive in step 11.
type Service struct {
	db *db.DB
}

// NewService wires the service.
func NewService(database *db.DB) *Service {
	return &Service{db: database}
}

// Snapshot is the status of every seat of an event at one moment
// (docs/spec.md 13.2), the starting point the realtime diffs are applied to.
type Snapshot struct {
	EventID uuid.UUID
	// AsOf is the database time of the read.
	AsOf time.Time
	// Status has one byte per seat in seat_idx order: 'A' available,
	// 'H' held, 'S' sold.
	Status string
	// Versions[i] is the version of the seat with seat_idx i (ADR-0008).
	Versions []int64
}

// Snapshot reads the status of every seat of a published or cancelled
// event. Drafts and unknown events are ErrEventNotFound.
//
// One statement reads the event and all its seats, so the snapshot is
// consistent and AsOf is exactly the moment of the read. Postgres builds
// the status string and the versions array itself and returns them as one
// row; Go receives a string and a []int64 without touching each seat
// (about 36 allocations for 20,000 seats instead of two per seat with one
// row per seat; numbers in docs/steps/09-publish-seatmap.md).
func (s *Service) Snapshot(ctx context.Context, eventID uuid.UUID) (Snapshot, error) {
	row, err := inventorydb.New(s.db.Pool).GetSeatSnapshot(ctx, eventID)
	if db.IsNoRows(err) {
		return Snapshot{}, ErrEventNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("read seat snapshot: %w", err)
	}
	if row.Status != eventPublished && row.Status != eventCancelled {
		return Snapshot{}, ErrEventNotFound
	}
	if len(row.Codes) != len(row.Versions) {
		// Both come from the same rows; a mismatch would be a query bug.
		return Snapshot{}, fmt.Errorf("snapshot of event %s has %d status codes but %d versions", eventID, len(row.Codes), len(row.Versions))
	}
	return Snapshot{EventID: eventID, AsOf: row.AsOf, Status: row.Codes, Versions: row.Versions}, nil
}

// SoldOut reports, for each of eventIDs, whether the event is sold out: it
// has seats and none of them is AVAILABLE or HELD (docs/spec.md 5.5). A held
// seat may still come back, so it does not count as sold. Unknown events
// and drafts (no seats) are false. Every requested id is in the map.
//
// It satisfies the events module's SeatAvailability interface, which the
// event list and details use for the SOLD_OUT sale state.
func (s *Service) SoldOut(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	result := make(map[uuid.UUID]bool, len(eventIDs))
	if len(eventIDs) == 0 {
		return result, nil
	}
	rows, err := inventorydb.New(s.db.Pool).ListSoldOut(ctx, eventIDs)
	if err != nil {
		return nil, fmt.Errorf("sold out: %w", err)
	}
	for _, r := range rows {
		result[r.EventID] = r.SoldOut
	}
	return result, nil
}
