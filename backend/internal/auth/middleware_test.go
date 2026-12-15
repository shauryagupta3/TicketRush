package auth

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

type fakeVerifier struct {
	principal identity.Principal
	valid     string
}

func (f fakeVerifier) VerifyAccessToken(token string) (identity.Principal, error) {
	if token != f.valid {
		return identity.Principal{}, ErrInvalidAccessToken.WithCause(errors.New("bad"))
	}
	return f.principal, nil
}

func TestAuthenticate(t *testing.T) {
	p := identity.Principal{UserID: uuid.New(), Role: identity.RoleCustomer}
	verifier := fakeVerifier{principal: p, valid: "good-token"}

	run := func(t *testing.T, protected bool, header string) (*httptest.ResponseRecorder, *identity.Principal, string) {
		t.Helper()
		var buf bytes.Buffer
		logger := logging.New(&buf, slog.LevelInfo, "json")
		var seen *identity.Principal
		h := Authenticate(verifier, func(*http.Request) bool { return protected }, logger)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got, ok := identity.From(r.Context()); ok {
					seen = &got
				}
				logger.InfoContext(r.Context(), "in handler")
				w.WriteHeader(http.StatusNoContent)
			}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec, seen, buf.String()
	}

	t.Run("public operation ignores the header", func(t *testing.T) {
		rec, seen, _ := run(t, false, "Bearer garbage")
		assert.Equal(t, http.StatusNoContent, rec.Code)
		assert.Nil(t, seen)
	})

	t.Run("valid token", func(t *testing.T) {
		rec, seen, logs := run(t, true, "Bearer good-token")
		assert.Equal(t, http.StatusNoContent, rec.Code)
		require.NotNil(t, seen)
		assert.Equal(t, p, *seen)
		assert.Contains(t, logs, `"user_id":"`+p.UserID.String()+`"`)
	})

	t.Run("scheme is case-insensitive", func(t *testing.T) {
		rec, _, _ := run(t, true, "bearer good-token")
		assert.Equal(t, http.StatusNoContent, rec.Code)
	})

	tests := map[string]struct {
		header        string
		wantChallenge string
	}{
		"missing":       {"", `Bearer realm="ticketrush"`},
		"basic auth":    {"Basic YW5hOnB3", `Bearer realm="ticketrush"`},
		"no token":      {"Bearer", `Bearer realm="ticketrush"`},
		"blank token":   {"Bearer    ", `Bearer realm="ticketrush"`},
		"invalid token": {"Bearer bad-token", `Bearer realm="ticketrush", error="invalid_token"`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec, seen, _ := run(t, true, tt.header)
			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Nil(t, seen, "the handler must not run")
			assert.Equal(t, tt.wantChallenge, rec.Header().Get("WWW-Authenticate"))
			assert.True(t, strings.Contains(rec.Body.String(), `"code":"UNAUTHENTICATED"`), rec.Body.String())
		})
	}
}

func TestRefreshCookie(t *testing.T) {
	c := refreshCookie("tok", 720*60*60*1e9, true)
	for _, part := range []string{"tr_refresh=tok", "Path=/api/v1/auth", "Max-Age=2592000", "HttpOnly", "Secure", "SameSite=Strict"} {
		assert.Contains(t, c, part)
	}

	cleared := clearedRefreshCookie(false)
	assert.Contains(t, cleared, "Max-Age=0")
	assert.Contains(t, cleared, "tr_refresh=;")
	assert.NotContains(t, cleared, "Secure")
}

func TestSetCookieOnError(t *testing.T) {
	_, ok := SetCookieOnError(ErrSessionEnded)
	assert.False(t, ok)

	cookie, ok := SetCookieOnError(sessionEndedError{err: ErrSessionEnded, clearCookie: "x=; Max-Age=0"})
	assert.True(t, ok)
	assert.Equal(t, "x=; Max-Age=0", cookie)
	assert.ErrorIs(t, sessionEndedError{err: ErrSessionEnded}, ErrSessionEnded)
}
