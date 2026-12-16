package auth

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shauryagupta3/TicketRush/backend/internal/auth/authdb"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// User is an account as the rest of the system sees it (no password hash).
type User struct {
	ID        uuid.UUID
	Email     string
	Role      identity.Role
	CreatedAt time.Time
}

// Session is what a successful register, login or refresh hands back.
type Session struct {
	AccessToken string
	// ExpiresIn is the access token's lifetime.
	ExpiresIn time.Duration
	// RefreshToken goes to the client in the HttpOnly cookie, never in JSON.
	RefreshToken string
	// RefreshTTL is the refresh token's lifetime (the cookie's Max-Age).
	RefreshTTL time.Duration
	User       User
}

// Service holds the auth business rules: registration, login with lockout,
// refresh-token rotation with reuse detection, logout.
type Service struct {
	db     *db.DB
	hasher *Hasher
	tokens *TokenIssuer
	cfg    config.Auth
	logger *slog.Logger
}

// NewService wires the service.
func NewService(database *db.DB, hasher *Hasher, tokens *TokenIssuer, cfg config.Auth, logger *slog.Logger) *Service {
	return &Service{db: database, hasher: hasher, tokens: tokens, cfg: cfg, logger: logger}
}

// normalizeEmail makes "  Ana@Example.COM " and "ana@example.com" the same
// account. Stored emails are always normalized.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Register creates a customer account and starts a session. Length and
// format rules were already checked against the OpenAPI spec.
func (s *Service) Register(ctx context.Context, email, password string) (Session, error) {
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return Session{}, err
	}

	var session Session
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		row, err := q.CreateUser(ctx, authdb.CreateUserParams{
			Email:        normalizeEmail(email),
			PasswordHash: hash,
			Role:         string(identity.RoleCustomer),
		})
		if db.IsUniqueViolation(err, "users_email_lower_key") {
			return ErrEmailTaken
		}
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		session, err = s.startSession(ctx, q, toUser(row.ID, row.Email, row.Role, row.CreatedAt), uuid.Nil)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	s.logger.InfoContext(ctx, "user registered", slog.String(logging.KeyUserID, session.User.ID.String()))
	return session, nil
}

// Password length limits, as in the OpenAPI schema (RegisterRequest). They
// are checked here only for CreateUser, whose callers do not come through
// HTTP.
const (
	minPasswordLen = 10
	maxPasswordLen = 128
)

// CreateUser creates an account with any role, without starting a session.
// It is for trusted callers (the seed command; admin tools later), so it
// checks no caller: registration over HTTP always creates customers. Emails
// are normalized as in Register; a taken email gives ErrEmailTaken.
func (s *Service) CreateUser(ctx context.Context, email, password string, role identity.Role) (User, error) {
	email = normalizeEmail(email)
	fields := map[string]string{}
	if !role.Valid() {
		fields["role"] = "must be customer, organizer or admin"
	}
	if !strings.Contains(email, "@") {
		fields["email"] = "must be a valid email"
	}
	if n := utf8.RuneCountInString(password); n < minPasswordLen || n > maxPasswordLen {
		fields["password"] = fmt.Sprintf("must be %d to %d characters", minPasswordLen, maxPasswordLen)
	}
	if len(fields) > 0 {
		return User{}, apperr.FieldErrors(fields)
	}

	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return User{}, err
	}
	row, err := authdb.New(s.db.Pool).CreateUser(ctx, authdb.CreateUserParams{
		Email:        email,
		PasswordHash: hash,
		Role:         string(role),
	})
	switch {
	case db.IsUniqueViolation(err, "users_email_lower_key"):
		return User{}, ErrEmailTaken
	case db.IsCheckViolation(err, "users_email_check"):
		return User{}, apperr.FieldErrors(map[string]string{"email": "must be a valid email"}).WithCause(err)
	case err != nil:
		return User{}, fmt.Errorf("create user: %w", err)
	}
	user := toUser(row.ID, row.Email, row.Role, row.CreatedAt)
	s.logger.InfoContext(ctx, "user created",
		slog.String(logging.KeyUserID, user.ID.String()),
		slog.String("role", string(user.Role)))
	return user, nil
}

// UserByEmail finds an account regardless of letter case and surrounding
// spaces, or returns ErrUserNotFound. For trusted callers (the seed
// command); it checks no caller.
func (s *Service) UserByEmail(ctx context.Context, email string) (User, error) {
	row, err := authdb.New(s.db.Pool).GetUserByEmail(ctx, normalizeEmail(email))
	if db.IsNoRows(err) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find user: %w", err)
	}
	return toUser(row.ID, row.Email, row.Role, row.CreatedAt), nil
}

// Login checks email and password and starts a session.
//
// Order matters: a locked account is refused before the password is checked
// (so guessing cannot continue during a lock), and a disabled account is only
// revealed to someone who knows the password.
func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	q := authdb.New(s.db.Pool)
	candidate, err := q.GetLoginCandidate(ctx, normalizeEmail(email))
	if db.IsNoRows(err) {
		// Spend the same time as a real check so timing does not reveal
		// that the email has no account.
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, err
		}
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("find user: %w", err)
	}

	if candidate.Locked {
		return Session{}, lockedError(candidate.LockedUntil)
	}

	ok, err := s.hasher.Verify(ctx, password, candidate.PasswordHash)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		failed, err := q.RecordFailedLogin(ctx, authdb.RecordFailedLoginParams{
			ID:             candidate.ID,
			MaxFailures:    s.cfg.LoginMaxFailures,
			LockoutSeconds: s.cfg.LoginLockout.Seconds(),
		})
		if err != nil {
			return Session{}, fmt.Errorf("record failed login: %w", err)
		}
		if failed.Locked {
			s.logger.WarnContext(ctx, "account locked after failed logins", slog.String(logging.KeyUserID, candidate.ID.String()))
		}
		return Session{}, ErrInvalidCredentials
	}

	if candidate.DisabledAt != nil {
		return Session{}, ErrAccountDisabled
	}

	var session Session
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		qtx := authdb.New(tx)
		if err := qtx.ResetFailedLogins(ctx, candidate.ID); err != nil {
			return fmt.Errorf("reset failed logins: %w", err)
		}
		session, err = s.startSession(ctx, qtx, toUser(candidate.ID, candidate.Email, candidate.Role, candidate.CreatedAt), uuid.Nil)
		return err
	})
	return session, err
}

// lockedError builds ACCOUNT_LOCKED with Retry-After until the lock ends.
func lockedError(until *time.Time) error {
	e := ErrAccountLocked
	if until != nil {
		if wait := time.Until(*until); wait > 0 {
			e = e.WithRetryAfter(wait)
		}
	}
	return e
}

// Refresh exchanges a refresh token for a new one plus a new access token.
//
// The presented token's row is locked (SELECT ... FOR UPDATE), so two
// requests with the same token are handled one after the other:
//
//   - first use: mark it rotated, issue a new token in the same family;
//   - used again within RefreshReuseGrace (two tabs refreshing at the same
//     moment): issue another token in the family, nothing is revoked;
//   - used again later: someone replayed an old token, probably stolen.
//     Revoke the whole family, ending every session of that login.
//
// See docs/learn/refresh-token-rotation.md.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	if refreshToken == "" {
		return Session{}, ErrSessionEnded
	}

	var (
		session       Session
		reuseDetected bool
		disabled      bool
		familyID      uuid.UUID
	)
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		token, err := q.LockRefreshToken(ctx, authdb.LockRefreshTokenParams{
			TokenHash:    hashRefreshToken(refreshToken),
			GraceSeconds: s.cfg.RefreshReuseGrace.Seconds(),
		})
		if db.IsNoRows(err) {
			return ErrSessionEnded
		}
		if err != nil {
			return fmt.Errorf("find refresh token: %w", err)
		}
		familyID = token.FamilyID

		switch {
		case token.RevokedAt != nil, token.Expired:
			return ErrSessionEnded
		case token.RotatedAt != nil && !token.RotatedWithinGrace:
			// Commit the revocation, then report the failure (below):
			// returning an error here would roll the revocation back.
			if _, err := q.RevokeRefreshFamily(ctx, token.FamilyID); err != nil {
				return fmt.Errorf("revoke family: %w", err)
			}
			reuseDetected = true
			return nil
		}

		user, err := q.GetUserByID(ctx, token.UserID)
		if err != nil {
			return fmt.Errorf("load user: %w", err)
		}
		if user.DisabledAt != nil {
			if _, err := q.RevokeRefreshFamily(ctx, token.FamilyID); err != nil {
				return fmt.Errorf("revoke family: %w", err)
			}
			disabled = true
			return nil
		}
		if err := q.MarkRefreshTokenRotated(ctx, token.ID); err != nil {
			return fmt.Errorf("mark rotated: %w", err)
		}
		session, err = s.startSession(ctx, q, toUser(user.ID, user.Email, user.Role, user.CreatedAt), token.FamilyID)
		return err
	})
	switch {
	case err != nil:
		return Session{}, err
	case reuseDetected:
		s.logger.WarnContext(ctx, "refresh token reused after rotation; login revoked",
			slog.String("family_id", familyID.String()))
		return Session{}, ErrSessionEnded
	case disabled:
		return Session{}, ErrAccountDisabled
	}
	return session, nil
}

// Logout revokes the login the refresh token belongs to. Unknown, empty or
// already revoked tokens are not an error: logging out twice is fine.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	if _, err := authdb.New(s.db.Pool).RevokeRefreshFamilyByToken(ctx, hashRefreshToken(refreshToken)); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// Me returns the account of the authenticated caller.
func (s *Service) Me(ctx context.Context) (User, error) {
	p, err := identity.Require(ctx)
	if err != nil {
		return User{}, err
	}
	row, err := authdb.New(s.db.Pool).GetUserByID(ctx, p.UserID)
	if db.IsNoRows(err) {
		// The token is valid but the account is gone: treat as logged out.
		return User{}, ErrInvalidAccessToken
	}
	if err != nil {
		return User{}, fmt.Errorf("load user: %w", err)
	}
	return toUser(row.ID, row.Email, row.Role, row.CreatedAt), nil
}

// VerifyAccessToken checks a bearer token; used by the auth middleware.
func (s *Service) VerifyAccessToken(token string) (identity.Principal, error) {
	p, err := s.tokens.Verify(token)
	if err != nil {
		return identity.Principal{}, ErrInvalidAccessToken.WithCause(err)
	}
	return p, nil
}

// startSession stores a new refresh token (in familyID, or a new family when
// familyID is uuid.Nil, i.e. a new login) and issues an access token.
func (s *Service) startSession(ctx context.Context, q *authdb.Queries, user User, familyID uuid.UUID) (Session, error) {
	if familyID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return Session{}, fmt.Errorf("new family id: %w", err)
		}
		familyID = id
	}
	refresh, hash, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	if err := q.InsertRefreshToken(ctx, authdb.InsertRefreshTokenParams{
		UserID:     user.ID,
		FamilyID:   familyID,
		TokenHash:  hash,
		TtlSeconds: s.cfg.RefreshTokenTTL.Seconds(),
	}); err != nil {
		return Session{}, fmt.Errorf("store refresh token: %w", err)
	}
	access, err := s.tokens.Issue(identity.Principal{UserID: user.ID, Role: user.Role})
	if err != nil {
		return Session{}, err
	}
	return Session{
		AccessToken:  access,
		ExpiresIn:    s.tokens.TTL(),
		RefreshToken: refresh,
		RefreshTTL:   s.cfg.RefreshTokenTTL,
		User:         user,
	}, nil
}

func toUser(id uuid.UUID, email, role string, createdAt time.Time) User {
	return User{ID: id, Email: email, Role: identity.Role(role), CreatedAt: createdAt}
}
