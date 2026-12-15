package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
)

const testSecret = "test-secret-that-is-at-least-32-bytes-long"

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func newIssuer(c *fakeClock) *TokenIssuer {
	return NewTokenIssuer(testSecret, 15*time.Minute, c.now)
}

func TestTokenIssuer_RoundTrip(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	issuer := newIssuer(clock)
	p := identity.Principal{UserID: uuid.New(), Role: identity.RoleOrganizer}

	token, err := issuer.Issue(p)
	require.NoError(t, err)

	got, err := issuer.Verify(token)
	require.NoError(t, err)
	assert.Equal(t, p, got)
	assert.Equal(t, 15*time.Minute, issuer.TTL())

	again, err := issuer.Issue(p)
	require.NoError(t, err)
	assert.NotEqual(t, token, again, "same user, same second: still a different token (jti)")
}

func TestTokenIssuer_Expiry(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	issuer := newIssuer(clock)
	token, err := issuer.Issue(identity.Principal{UserID: uuid.New(), Role: identity.RoleCustomer})
	require.NoError(t, err)

	clock.t = clock.t.Add(15*time.Minute + 4*time.Second)
	_, err = issuer.Verify(token)
	assert.NoError(t, err, "within the 5 s leeway for clock differences")

	clock.t = clock.t.Add(2 * time.Second)
	_, err = issuer.Verify(token)
	assert.ErrorIs(t, err, errInvalidToken)
	assert.ErrorIs(t, err, jwt.ErrTokenExpired)
}

func TestTokenIssuer_RejectsForgedOrForeignTokens(t *testing.T) {
	clock := &fakeClock{t: time.Now()}
	issuer := newIssuer(clock)
	valid, err := issuer.Issue(identity.Principal{UserID: uuid.New(), Role: identity.RoleCustomer})
	require.NoError(t, err)

	sign := func(method jwt.SigningMethod, key any, claims jwt.Claims) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		require.NoError(t, err)
		return s
	}
	base := func() accessClaims {
		return accessClaims{Role: identity.RoleAdmin, RegisteredClaims: jwt.RegisteredClaims{
			Issuer: tokenIssuer, Audience: jwt.ClaimStrings{tokenAudience}, Subject: uuid.NewString(),
			IssuedAt: jwt.NewNumericDate(clock.t), ExpiresAt: jwt.NewNumericDate(clock.t.Add(time.Minute)),
		}}
	}
	with := func(edit func(*accessClaims)) accessClaims { c := base(); edit(&c); return c }

	parts := strings.Split(valid, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(payload), `"customer"`, `"admin"`, 1))) + "." + parts[2]

	tests := map[string]string{
		"alg none":       sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, base()),
		"other HMAC alg": sign(jwt.SigningMethodHS512, []byte(testSecret), base()),
		"wrong secret":   sign(jwt.SigningMethodHS256, []byte("another-secret-that-is-32-bytes-long!!"), base()),
		"tampered role":  tampered,
		"wrong issuer":   sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.Issuer = "evil" })),
		"wrong audience": sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.Audience = jwt.ClaimStrings{"other-api"} })),
		"no expiry":      sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.ExpiresAt = nil })),
		"subject not id": sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.Subject = "ana" })),
		"unknown role":   sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.Role = "root" })),
		"issued later":   sign(jwt.SigningMethodHS256, []byte(testSecret), with(func(c *accessClaims) { c.IssuedAt = jwt.NewNumericDate(clock.t.Add(time.Hour)) })),
		"garbage":        "not.a.token",
		"empty":          "",
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := issuer.Verify(token)
			assert.ErrorIs(t, err, errInvalidToken)
		})
	}
}

func TestNewRefreshToken(t *testing.T) {
	token, hash, err := newRefreshToken()
	require.NoError(t, err)

	raw, err := base64.RawURLEncoding.DecodeString(token)
	require.NoError(t, err)
	assert.Len(t, raw, 32, "256 bits of randomness")
	assert.Len(t, hash, 32, "SHA-256")
	assert.Equal(t, hash, hashRefreshToken(token))

	other, _, err := newRefreshToken()
	require.NoError(t, err)
	assert.NotEqual(t, token, other)
}
