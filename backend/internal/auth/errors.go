package auth

import "github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"

// Errors the auth module returns (docs/spec.md 16.3).
var (
	// ErrEmailTaken: registration with an email that already has an account.
	ErrEmailTaken = apperr.New(apperr.Conflict, "EMAIL_TAKEN", "An account with this email already exists.")

	// ErrInvalidCredentials: wrong email or wrong password. Deliberately the
	// same for both, so login does not reveal which emails have accounts.
	ErrInvalidCredentials = apperr.New(apperr.Unauthenticated, "INVALID_CREDENTIALS", "The email or password is not correct.")

	// ErrAccountLocked: too many failed logins; RetryAfter says until when.
	ErrAccountLocked = apperr.New(apperr.Forbidden, "ACCOUNT_LOCKED", "Too many failed logins. Try again later.")

	// ErrAccountDisabled: an admin disabled the account.
	ErrAccountDisabled = apperr.New(apperr.Forbidden, "ACCOUNT_DISABLED", "This account has been disabled.")

	// ErrSessionEnded: the refresh token is missing, unknown, expired, revoked
	// or was reused. The client must log in again.
	ErrSessionEnded = apperr.New(apperr.Unauthenticated, "UNAUTHENTICATED", "Your session has ended. Please log in again.")

	// ErrUserNotFound: no account has this email (UserByEmail; never
	// returned by login, which must not reveal which emails exist).
	ErrUserNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "The user was not found.")

	// ErrInvalidAccessToken: the bearer token is malformed, forged or expired.
	ErrInvalidAccessToken = apperr.New(apperr.Unauthenticated, "UNAUTHENTICATED", "Your access token is invalid or has expired.")
)
