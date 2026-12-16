package events

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// Errors of publishing and the seat map (docs/spec.md 8.10, 16.3). Names
// carry "Publish" or "SeatMap" so they cannot clash with the errors of the
// rest of the module (errors.go), which was built in parallel.
var (
	// ErrPublishEventNotFound: no such event.
	ErrPublishEventNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "The event was not found.")

	// ErrPublishNotDraft: only a draft can be published; this one is
	// already published or cancelled. Same code as every other change to a
	// non-draft (EVENT_NOT_EDITABLE).
	ErrPublishNotDraft = apperr.New(apperr.Unprocessable, "EVENT_NOT_EDITABLE", "Only a draft can be published; this event is not a draft.")

	// ErrEventNotPublishable: the draft is incomplete. With unmapped
	// sections, details.sections lists their ids so the organizer's page
	// can point at them.
	ErrEventNotPublishable = apperr.New(apperr.Unprocessable, "EVENT_NOT_PUBLISHABLE", "Every section of the venue needs a price tier before the event can be published.")

	// ErrPublishNoTiers: the draft has no price tiers at all.
	ErrPublishNoTiers = ErrEventNotPublishable.WithMessage("The event has no price tiers.")

	// ErrPublishEventStarted: the event's start time has passed; nobody
	// could buy a ticket.
	ErrPublishEventStarted = ErrEventNotPublishable.WithMessage("The event has already started, so it cannot be published.")

	// ErrSeatMapNotFound: no such event, or it is a draft (drafts have no
	// seats and are not public).
	ErrSeatMapNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "The event was not found.")
)
