package events

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// errPublishNotImplemented marks the placeholders of the step 09 contract
// commit. Step 09 deletes this file; none may remain when it is merged.
var errPublishNotImplemented = apperr.New(apperr.Unavailable, "NOT_IMPLEMENTED", "Not implemented yet.")
