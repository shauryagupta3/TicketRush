package events

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCursor_RoundTripKeepsMicroseconds(t *testing.T) {
	// Postgres stores microseconds; the cursor must give them back exactly or
	// keyset pagination would skip or repeat rows with equal seconds.
	at := time.Date(2027, 1, 2, 3, 4, 5, 123456000, time.UTC)
	id := uuid.MustParse("01938a7e-0000-7000-8000-000000000001")

	c, err := decodeCursor(cursorPublic, encodeCursor(cursorPublic, at, id))
	require.NoError(t, err)
	assert.True(t, at.Equal(c.Time))
	assert.Equal(t, id, c.ID)
}

func TestCursor_IsURLSafe(t *testing.T) {
	s := encodeCursor(cursorOrg, time.Now(), uuid.New())
	assert.NotContains(t, s, "+")
	assert.NotContains(t, s, "/")
	assert.NotContains(t, s, "=")
	assert.LessOrEqual(t, len(s), 200, "the spec limits cursor to 200 characters")
}

func TestCursor_RejectsGarbage(t *testing.T) {
	valid := encodeCursor(cursorPublic, time.Now(), uuid.New())
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

	tests := []struct {
		name   string
		cursor string
	}{
		{"not base64", "!!!"},
		{"base64 of not JSON", b64("hello")},
		{"JSON of the wrong shape", b64(`[1,2,3]`)},
		{"missing time", b64(`{"k":"p","id":"01938a7e-0000-7000-8000-000000000001"}`)},
		{"missing id", b64(`{"k":"p","t":"2027-01-01T00:00:00Z"}`)},
		{"bad id", b64(`{"k":"p","t":"2027-01-01T00:00:00Z","id":"nope"}`)},
		{"cursor of the other list", encodeCursor(cursorOrg, time.Now(), uuid.New())},
		{"padded base64", valid + "=="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodeCursor(cursorPublic, tt.cursor)
			require.ErrorIs(t, err, ErrInvalidCursor)
		})
	}
}

func TestPageSize(t *testing.T) {
	assert.Equal(t, DefaultPageSize, pageSize(0))
	assert.Equal(t, DefaultPageSize, pageSize(-3))
	assert.Equal(t, 1, pageSize(1))
	assert.Equal(t, MaxPageSize, pageSize(MaxPageSize))
	assert.Equal(t, MaxPageSize, pageSize(MaxPageSize+1))
}
