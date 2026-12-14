package apperr_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

func TestError_IsMatchesByCodeAcrossCopies(t *testing.T) {
	errSeatTaken := apperr.New(apperr.Conflict, "SEAT_UNAVAILABLE", "Seats are taken.")

	copied := errSeatTaken.
		WithDetails(map[string]any{"seats": []int{4}}).
		WithCause(errors.New("0 rows updated")).
		WithMessage("1 seat is no longer available.")
	wrapped := fmt.Errorf("place hold: %w", copied)

	assert.ErrorIs(t, wrapped, errSeatTaken)
	assert.NotErrorIs(t, wrapped, apperr.ErrNotFound)
}

func TestError_WithMethodsDoNotModifyTheOriginal(t *testing.T) {
	original := apperr.New(apperr.Conflict, "X", "original")

	_ = original.WithMessage("changed").
		WithDetails(map[string]any{"a": 1}).
		WithCause(errors.New("cause")).
		WithRetryAfter(time.Second)

	assert.Equal(t, "original", original.Message)
	assert.Nil(t, original.Details)
	assert.False(t, original.HasCause())
	assert.Zero(t, original.RetryAfter)
}

func TestError_TextIncludesCauseButMessageDoesNot(t *testing.T) {
	err := apperr.ErrInternal.WithCause(errors.New("connection refused"))

	assert.Equal(t, "INTERNAL: Something went wrong on our side.: connection refused", err.Error())
	assert.Equal(t, "Something went wrong on our side.", err.Message)
	assert.EqualError(t, errors.Unwrap(err), "connection refused")
}

func TestAs(t *testing.T) {
	wrapped := fmt.Errorf("handler: %w", apperr.ErrForbidden)

	ae, ok := apperr.As(wrapped)
	require.True(t, ok)
	assert.Equal(t, "FORBIDDEN", ae.Code)

	_, ok = apperr.As(errors.New("plain"))
	assert.False(t, ok)
}

func TestFieldErrors(t *testing.T) {
	err := apperr.FieldErrors(map[string]string{"email": "must be a valid email"})

	assert.Equal(t, "VALIDATION_FAILED", err.Code)
	assert.Equal(t, map[string]any{"fields": map[string]string{"email": "must be a valid email"}}, err.Details)
}

func TestKind_String(t *testing.T) {
	assert.Equal(t, "conflict", apperr.Conflict.String())
	assert.Equal(t, "unknown", apperr.Kind(200).String())
}
