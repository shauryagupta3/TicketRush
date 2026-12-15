// Package identity carries the authenticated caller (the principal) through
// a request's context.
//
// The auth module's middleware puts the principal in the context after
// checking the access token; every other module reads it from here. Keeping
// it in platform means modules depend on this small package, not on the auth
// module itself.
package identity

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Role is what a user is allowed to do (docs/spec.md 6.1).
type Role string

// The three roles.
const (
	RoleCustomer  Role = "customer"
	RoleOrganizer Role = "organizer"
	RoleAdmin     Role = "admin"
)

// Valid reports whether r is one of the known roles.
func (r Role) Valid() bool {
	switch r {
	case RoleCustomer, RoleOrganizer, RoleAdmin:
		return true
	default:
		return false
	}
}

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID uuid.UUID
	Role   Role
}

type principalKey struct{}

// With returns a copy of ctx carrying p.
func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// From returns the principal in ctx, if the request was authenticated.
func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Require returns the principal, or UNAUTHENTICATED if there is none, or
// FORBIDDEN if roles is not empty and the principal has none of them.
// Handlers call it for operations restricted to some roles.
func Require(ctx context.Context, roles ...Role) (Principal, error) {
	p, ok := From(ctx)
	if !ok {
		return Principal{}, apperr.ErrUnauthenticated
	}
	if len(roles) > 0 && !slices.Contains(roles, p.Role) {
		return Principal{}, apperr.ErrForbidden
	}
	return p, nil
}
