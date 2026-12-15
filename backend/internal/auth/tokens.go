package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
)

const (
	tokenIssuer   = "ticketrush"
	tokenAudience = "ticketrush-api"
	// clockLeeway tolerates small clock differences between API instances.
	clockLeeway = 5 * time.Second
	// refreshTokenBytes of randomness: 256 bits, impossible to guess.
	refreshTokenBytes = 32
)

// accessClaims is the access token's payload.
type accessClaims struct {
	Role identity.Role `json:"role"`
	jwt.RegisteredClaims
}

// TokenIssuer creates and checks access tokens: short-lived JWTs signed
// with HS256. They are verified without a database lookup, which is why they
// are short-lived; the refresh token is the long-lived, revocable part.
type TokenIssuer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewTokenIssuer returns an issuer signing with secret.
func NewTokenIssuer(secret string, ttl time.Duration, now func() time.Time) *TokenIssuer {
	return &TokenIssuer{secret: []byte(secret), ttl: ttl, now: now}
}

// Issue returns a signed access token for p. Each token gets a unique ID
// (jti): without it, two tokens for the same user issued in the same second
// would be byte-for-byte identical, because JWT times have one-second
// resolution.
func (t *TokenIssuer) Issue(p identity.Principal) (string, error) {
	now := t.now()
	jti, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("token id: %w", err)
	}
	claims := accessClaims{
		Role: p.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti.String(),
			Issuer:    tokenIssuer,
			Audience:  jwt.ClaimStrings{tokenAudience},
			Subject:   p.UserID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(t.ttl)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
	if err != nil {
		return "", fmt.Errorf("sign access token: %w", err)
	}
	return signed, nil
}

// TTL is how long issued tokens are valid.
func (t *TokenIssuer) TTL() time.Duration { return t.ttl }

var errInvalidToken = errors.New("invalid access token")

// Verify checks the signature, algorithm, issuer, audience and expiry, and
// returns the principal. Only HS256 is accepted, which blocks the classic
// "alg: none" and algorithm-confusion attacks.
func (t *TokenIssuer) Verify(token string) (identity.Principal, error) {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithAudience(tokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(clockLeeway),
		jwt.WithTimeFunc(t.now),
	)
	var claims accessClaims
	if _, err := parser.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return t.secret, nil }); err != nil {
		return identity.Principal{}, fmt.Errorf("%w: %w", errInvalidToken, err)
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return identity.Principal{}, fmt.Errorf("%w: subject is not a user id", errInvalidToken)
	}
	if !claims.Role.Valid() {
		return identity.Principal{}, fmt.Errorf("%w: unknown role %q", errInvalidToken, claims.Role)
	}
	return identity.Principal{UserID: userID, Role: claims.Role}, nil
}

// newRefreshToken returns a random refresh token and the hash to store.
// Only the hash goes into the database.
func newRefreshToken() (token string, hash []byte, err error) {
	raw := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("generate refresh token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashRefreshToken(token), nil
}

// hashRefreshToken is SHA-256 of the token. A fast hash is right here: the
// token is 256 random bits, so unlike a password it cannot be guessed, and
// the hash only has to stop a database leak from exposing usable tokens.
func hashRefreshToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
