package auth

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

const password = "correct horse battery"

func testAuthConfig() config.Auth {
	return config.Auth{
		JWTSecret:         testSecret,
		AccessTokenTTL:    15 * time.Minute,
		RefreshTokenTTL:   720 * time.Hour,
		RefreshReuseGrace: 30 * time.Second,
		LoginMaxFailures:  5,
		LoginLockout:      15 * time.Minute,
		CookieSecure:      true,
	}
}

func newTestService(t *testing.T, edit func(*config.Auth)) (*Service, *db.DB) {
	t.Helper()
	cfg := testAuthConfig()
	if edit != nil {
		edit(&cfg)
	}
	d := dbtest.Open(t)
	svc := NewService(d, NewHasher(fastParams, 8, 5*time.Second), NewTokenIssuer(cfg.JWTSecret, cfg.AccessTokenTTL, time.Now), cfg, logging.Discard())
	return svc, d
}

func exec(t *testing.T, d *db.DB, sql string, args ...any) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func queryInt(t *testing.T, d *db.DB, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, d.Pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

// ---------- registration ----------

func TestRegister_CreatesCustomerAndSession(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()

	s, err := svc.Register(ctx, "  Ana@Example.COM ", password)
	require.NoError(t, err)

	assert.Equal(t, "ana@example.com", s.User.Email, "emails are stored normalized")
	assert.Equal(t, identity.RoleCustomer, s.User.Role)
	assert.Equal(t, 15*time.Minute, s.ExpiresIn)
	assert.Equal(t, 720*time.Hour, s.RefreshTTL)

	p, err := svc.VerifyAccessToken(s.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, s.User.ID, p.UserID)

	var storedHash string
	require.NoError(t, d.Pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1", s.User.ID).Scan(&storedHash))
	assert.NotContains(t, storedHash, password)
	assert.Contains(t, storedHash, "$argon2id$")

	assert.Equal(t, 1, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND token_hash = $2", s.User.ID, hashRefreshToken(s.RefreshToken)))
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE token_hash = $1", []byte(s.RefreshToken)), "the raw token is never stored")
}

func TestRegister_RejectsTakenEmailInAnyCase(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	_, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	_, err = svc.Register(ctx, " ANA@example.com", "another password")
	assert.ErrorIs(t, err, ErrEmailTaken)
}

// ---------- accounts created by trusted callers (seed) ----------

func TestCreateUser_WithAnyRole(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()

	for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleOrganizer, identity.RoleCustomer} {
		email := " " + strings.ToUpper(string(role)) + "@Example.com"
		u, err := svc.CreateUser(ctx, email, password, role)
		require.NoError(t, err, role)
		assert.Equal(t, string(role)+"@example.com", u.Email, "normalized like registration")
		assert.Equal(t, role, u.Role)
		assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE user_id = $1", u.ID), "no session is started")

		// The account works like any other: login gives a token with the role.
		s, err := svc.Login(ctx, email, password)
		require.NoError(t, err)
		p, err := svc.VerifyAccessToken(s.AccessToken)
		require.NoError(t, err)
		assert.Equal(t, role, p.Role)
	}
}

func TestCreateUser_RejectsBadInput(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	_, err := svc.CreateUser(ctx, "ana@example.com", password, identity.RoleCustomer)
	require.NoError(t, err)

	tests := []struct {
		name, email, password string
		role                  identity.Role
		wantErr               error
		wantField             string
	}{
		{"taken email in another case", "ANA@example.com", password, identity.RoleAdmin, ErrEmailTaken, ""},
		{"unknown role", "bo@example.com", password, identity.Role("root"), apperr.ErrValidation, "role"},
		{"short password", "bo@example.com", "short", identity.RoleAdmin, apperr.ErrValidation, "password"},
		{"long password", "bo@example.com", strings.Repeat("p", 129), identity.RoleAdmin, apperr.ErrValidation, "password"},
		{"not an email", "bo", password, identity.RoleAdmin, apperr.ErrValidation, "email"},
		{"too short for the database", "@", password, identity.RoleAdmin, apperr.ErrValidation, "email"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.CreateUser(ctx, tt.email, tt.password, tt.role)
			require.ErrorIs(t, err, tt.wantErr)
			if tt.wantField != "" {
				ae, _ := apperr.As(err)
				assert.Contains(t, ae.Details["fields"], tt.wantField)
			}
		})
	}
}

func TestUserByEmail(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	created, err := svc.CreateUser(ctx, "org@example.com", password, identity.RoleOrganizer)
	require.NoError(t, err)

	u, err := svc.UserByEmail(ctx, " ORG@example.com ")
	require.NoError(t, err)
	assert.Equal(t, created, u)

	_, err = svc.UserByEmail(ctx, "nobody@example.com")
	assert.ErrorIs(t, err, ErrUserNotFound)
}

// ---------- login ----------

func TestLogin_Succeeds_EmailCaseDoesNotMatter(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	s, err := svc.Login(ctx, "ANA@Example.com ", password)
	require.NoError(t, err)
	assert.Equal(t, reg.User.ID, s.User.ID)
	assert.NotEqual(t, reg.RefreshToken, s.RefreshToken)
}

func TestLogin_WrongPasswordAndUnknownEmailLookTheSame(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	_, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	_, wrongPassword := svc.Login(ctx, "ana@example.com", "wrong password!")
	_, unknownEmail := svc.Login(ctx, "nobody@example.com", password)

	assert.ErrorIs(t, wrongPassword, ErrInvalidCredentials)
	assert.ErrorIs(t, unknownEmail, ErrInvalidCredentials)
	assert.Equal(t, wrongPassword.Error(), unknownEmail.Error())
}

func TestLogin_LocksAfterMaxFailures(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	for i := range 5 {
		_, err := svc.Login(ctx, "ana@example.com", "wrong password!")
		assert.ErrorIs(t, err, ErrInvalidCredentials, "attempt %d", i+1)
	}

	// Locked now: even the right password is refused, before it is checked.
	_, err = svc.Login(ctx, "ana@example.com", password)
	require.ErrorIs(t, err, ErrAccountLocked)
	ae, _ := apperr.As(err)
	assert.InDelta(t, (15 * time.Minute).Seconds(), ae.RetryAfter.Seconds(), 60)

	// The lock ends: the right password works and clears the state.
	exec(t, d, "UPDATE users SET locked_until = now() - interval '1 second' WHERE id = $1", reg.User.ID)
	_, err = svc.Login(ctx, "ana@example.com", password)
	require.NoError(t, err)
	assert.Equal(t, 0, queryInt(t, d, "SELECT failed_logins FROM users WHERE id = $1", reg.User.ID))
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM users WHERE id = $1 AND locked_until IS NOT NULL", reg.User.ID))
}

func TestLogin_SuccessResetsTheFailureCount(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	for range 4 {
		_, _ = svc.Login(ctx, "ana@example.com", "wrong password!")
	}
	_, err = svc.Login(ctx, "ana@example.com", password)
	require.NoError(t, err)
	assert.Equal(t, 0, queryInt(t, d, "SELECT failed_logins FROM users WHERE id = $1", reg.User.ID))

	_, err = svc.Login(ctx, "ana@example.com", "wrong password!")
	assert.ErrorIs(t, err, ErrInvalidCredentials, "a new count starts, not locked")
}

// Parallel failed logins must all be counted (the UPDATE is atomic), or an
// attacker could exceed the limit by sending guesses at the same time.
func TestLogin_ParallelFailuresAreAllCounted(t *testing.T) {
	svc, d := newTestService(t, func(c *config.Auth) { c.LoginMaxFailures = 100 })
	ctx := context.Background()
	reg, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { _, _ = svc.Login(ctx, "ana@example.com", "wrong password!") })
	}
	wg.Wait()

	assert.Equal(t, 20, queryInt(t, d, "SELECT failed_logins FROM users WHERE id = $1", reg.User.ID))
}

func TestLogin_DisabledAccount(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	exec(t, d, "UPDATE users SET disabled_at = now() WHERE id = $1", reg.User.ID)

	_, err = svc.Login(ctx, "ana@example.com", password)
	assert.ErrorIs(t, err, ErrAccountDisabled)

	_, err = svc.Login(ctx, "ana@example.com", "wrong password!")
	assert.ErrorIs(t, err, ErrInvalidCredentials, "disabled state is only revealed to someone who knows the password")
}

// ---------- refresh ----------

func TestRefresh_RotatesWithinTheSameLogin(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	first, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	second, err := svc.Refresh(ctx, first.RefreshToken)
	require.NoError(t, err)

	assert.NotEqual(t, first.RefreshToken, second.RefreshToken)
	assert.Equal(t, first.User.ID, second.User.ID)
	_, err = svc.VerifyAccessToken(second.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, 1, queryInt(t, d, "SELECT count(DISTINCT family_id) FROM refresh_tokens"), "same family")
	assert.Equal(t, 1, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE rotated_at IS NOT NULL"))

	third, err := svc.Refresh(ctx, second.RefreshToken)
	require.NoError(t, err)
	assert.NotEqual(t, second.RefreshToken, third.RefreshToken)
}

func TestRefresh_ReuseWithinGraceIsAllowed(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	first, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	_, err = svc.Refresh(ctx, first.RefreshToken)
	require.NoError(t, err)

	// A second tab sends the same (now rotated) token a moment later.
	again, err := svc.Refresh(ctx, first.RefreshToken)
	require.NoError(t, err)
	assert.NotEmpty(t, again.RefreshToken)
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NOT NULL"))
}

func TestRefresh_ReuseAfterGraceRevokesTheWholeLogin(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	first, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	second, err := svc.Refresh(ctx, first.RefreshToken)
	require.NoError(t, err)

	// An attacker replays the old token after the grace period.
	exec(t, d, "UPDATE refresh_tokens SET rotated_at = now() - interval '31 seconds' WHERE token_hash = $1", hashRefreshToken(first.RefreshToken))
	_, err = svc.Refresh(ctx, first.RefreshToken)
	require.ErrorIs(t, err, ErrSessionEnded)

	// The revocation was committed, not rolled back with the error, and it
	// covers the legitimate user's newest token too.
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL"))
	_, err = svc.Refresh(ctx, second.RefreshToken)
	assert.ErrorIs(t, err, ErrSessionEnded)
}

func TestRefresh_ReuseRevokesOnlyThatLogin(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	laptop, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	phone, err := svc.Login(ctx, "ana@example.com", password)
	require.NoError(t, err)

	_, err = svc.Refresh(ctx, laptop.RefreshToken)
	require.NoError(t, err)
	exec(t, d, "UPDATE refresh_tokens SET rotated_at = now() - interval '1 hour' WHERE token_hash = $1", hashRefreshToken(laptop.RefreshToken))
	_, err = svc.Refresh(ctx, laptop.RefreshToken)
	require.ErrorIs(t, err, ErrSessionEnded)

	_, err = svc.Refresh(ctx, phone.RefreshToken)
	assert.NoError(t, err, "the other device's login is untouched")
}

// Two (or ten) tabs refreshing at the same moment: the row lock makes them
// take turns, and all succeed within the grace period.
func TestRefresh_ParallelRefreshesOfOneToken(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	first, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	const tabs = 10
	tokens := make(chan string, tabs)
	errs := make(chan error, tabs)
	var wg sync.WaitGroup
	for range tabs {
		wg.Go(func() {
			s, err := svc.Refresh(ctx, first.RefreshToken)
			if err != nil {
				errs <- err
				return
			}
			tokens <- s.RefreshToken
		})
	}
	wg.Wait()
	close(tokens)
	close(errs)

	for err := range errs {
		t.Errorf("parallel refresh failed: %v", err)
	}
	seen := map[string]bool{}
	for tok := range tokens {
		assert.False(t, seen[tok], "every refresh gets its own new token")
		seen[tok] = true
	}
	assert.Len(t, seen, tabs)
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NOT NULL"))
}

func TestRefresh_RejectsUnknownExpiredAndEmptyTokens(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	s, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	_, err = svc.Refresh(ctx, "")
	assert.ErrorIs(t, err, ErrSessionEnded)
	_, err = svc.Refresh(ctx, "made-up-token")
	assert.ErrorIs(t, err, ErrSessionEnded)

	exec(t, d, "UPDATE refresh_tokens SET expires_at = now() - interval '1 second'")
	_, err = svc.Refresh(ctx, s.RefreshToken)
	assert.ErrorIs(t, err, ErrSessionEnded)
}

func TestRefresh_DisabledAccountEndsTheLogin(t *testing.T) {
	svc, d := newTestService(t, nil)
	ctx := context.Background()
	s, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	exec(t, d, "UPDATE users SET disabled_at = now() WHERE id = $1", s.User.ID)

	_, err = svc.Refresh(ctx, s.RefreshToken)
	assert.ErrorIs(t, err, ErrAccountDisabled)
	assert.Equal(t, 0, queryInt(t, d, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL"))
}

// ---------- logout and me ----------

func TestLogout_EndsThatLoginOnly(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	laptop, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)
	phone, err := svc.Login(ctx, "ana@example.com", password)
	require.NoError(t, err)

	require.NoError(t, svc.Logout(ctx, laptop.RefreshToken))
	_, err = svc.Refresh(ctx, laptop.RefreshToken)
	assert.ErrorIs(t, err, ErrSessionEnded)

	_, err = svc.Refresh(ctx, phone.RefreshToken)
	assert.NoError(t, err)

	assert.NoError(t, svc.Logout(ctx, laptop.RefreshToken), "logging out twice is fine")
	assert.NoError(t, svc.Logout(ctx, ""))
	assert.NoError(t, svc.Logout(ctx, "unknown"))
}

func TestMe(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	s, err := svc.Register(ctx, "ana@example.com", password)
	require.NoError(t, err)

	_, err = svc.Me(ctx)
	assert.ErrorIs(t, err, apperr.ErrUnauthenticated)

	u, err := svc.Me(identity.With(ctx, identity.Principal{UserID: s.User.ID, Role: identity.RoleCustomer}))
	require.NoError(t, err)
	assert.Equal(t, "ana@example.com", u.Email)

	_, err = svc.Me(identity.With(ctx, identity.Principal{UserID: uuid.New(), Role: identity.RoleCustomer}))
	assert.ErrorIs(t, err, ErrInvalidAccessToken, "valid token for a deleted account")
}

func TestVerifyAccessToken_WrapsFailures(t *testing.T) {
	svc, _ := newTestService(t, nil)
	_, err := svc.VerifyAccessToken("garbage")
	assert.ErrorIs(t, err, ErrInvalidAccessToken)
}
