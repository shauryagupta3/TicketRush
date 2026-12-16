package events

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// Errors the events module returns (docs/spec.md 16.3).
var (
	// ErrEventNotFound: no such event, or a draft asked for on the public API.
	ErrEventNotFound = apperr.ErrNotFound.WithMessage("The event was not found.")

	// ErrNotEventOwner: an organizer asked to see or change another
	// organizer's event.
	ErrNotEventOwner = apperr.ErrForbidden.WithMessage("Only the event's organizer or an admin can do this.")

	// ErrEventNotEditable: the change is not allowed in the event's status.
	// Drafts can change anything; published events only their admission
	// rate and cap; cancelled events nothing (docs/spec.md 5.5).
	ErrEventNotEditable = apperr.New(apperr.Unprocessable, "EVENT_NOT_EDITABLE", "This event can no longer be changed this way.")

	// ErrInvalidCursor: the cursor parameter is not one this API produced
	// for this list. The field key follows the request validator's naming
	// for query parameters (query.<name>), so a cursor that breaks the
	// schema and one that fails to decode give the same key.
	ErrInvalidCursor = apperr.FieldErrors(map[string]string{"query.cursor": "is not a valid cursor for this list"})
)
