package identity_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
)

func TestWithAndFrom(t *testing.T) {
	_, ok := identity.From(context.Background())
	assert.False(t, ok)

	p := identity.Principal{UserID: uuid.New(), Role: identity.RoleOrganizer}
	got, ok := identity.From(identity.With(context.Background(), p))
	require.True(t, ok)
	assert.Equal(t, p, got)
}

func TestRequire(t *testing.T) {
	organizer := identity.With(context.Background(), identity.Principal{UserID: uuid.New(), Role: identity.RoleOrganizer})

	_, err := identity.Require(context.Background())
	assert.ErrorIs(t, err, apperr.ErrUnauthenticated)

	_, err = identity.Require(organizer)
	assert.NoError(t, err, "no roles listed: any logged-in user")

	_, err = identity.Require(organizer, identity.RoleOrganizer, identity.RoleAdmin)
	assert.NoError(t, err)

	_, err = identity.Require(organizer, identity.RoleAdmin)
	assert.ErrorIs(t, err, apperr.ErrForbidden)
}

func TestRole_Valid(t *testing.T) {
	assert.True(t, identity.RoleCustomer.Valid())
	assert.True(t, identity.RoleAdmin.Valid())
	assert.False(t, identity.Role("root").Valid())
}
