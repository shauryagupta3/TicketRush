package events

import (
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Page sizes for event lists (docs/spec.md 16: cursor pagination).
const (
	DefaultPageSize = 20
	MaxPageSize     = 50
)

// Which list a cursor belongs to. A cursor from one list is refused by the
// other: their sort keys mean different things (start time vs creation time).
const (
	cursorPublic = "p"
	cursorOrg    = "o"
)

// cursor is the position after (public list) or before (organizer list)
// which the next page starts: the sort key of the last row of a page.
//
// It is sent to clients as base64url-encoded JSON. Clients must treat it as
// opaque; the format can change without notice (ADR-0015).
type cursor struct {
	Kind string    `json:"k"`
	Time time.Time `json:"t"`
	ID   uuid.UUID `json:"id"`
}

// encodeCursor returns the opaque cursor for a page that ends at (t, id).
func encodeCursor(kind string, t time.Time, id uuid.UUID) string {
	// Marshalling a struct of a string, a time and a UUID cannot fail.
	b, _ := json.Marshal(cursor{Kind: kind, Time: t.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeCursor parses a cursor of the given kind, or returns ErrInvalidCursor.
func decodeCursor(kind, s string) (cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, ErrInvalidCursor
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return cursor{}, ErrInvalidCursor
	}
	if c.Kind != kind || c.Time.IsZero() || c.ID == uuid.Nil {
		return cursor{}, ErrInvalidCursor
	}
	return c, nil
}

// pageSize applies the default and the maximum. The OpenAPI schema already
// limits the parameter; this keeps service callers that skip the HTTP layer
// within bounds too.
func pageSize(limit int) int {
	switch {
	case limit <= 0:
		return DefaultPageSize
	case limit > MaxPageSize:
		return MaxPageSize
	default:
		return limit
	}
}
