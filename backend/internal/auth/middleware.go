package auth

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// TokenVerifier checks an access token and returns who it belongs to.
type TokenVerifier interface {
	VerifyAccessToken(token string) (identity.Principal, error)
}

// Authenticate returns middleware that, for operations that require a
// logged-in user, checks the `Authorization: Bearer <token>` header and puts
// the caller into the context (identity.From) and into every log line
// (user_id). Missing or invalid tokens get 401 UNAUTHENTICATED with a
// WWW-Authenticate header (RFC 6750).
//
// requiresAuth decides per request; it is built from the OpenAPI spec's
// `security` sections. Public operations pass through untouched, even with an
// Authorization header.
func Authenticate(verifier TokenVerifier, requiresAuth func(*http.Request) bool, logger *slog.Logger) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requiresAuth(r) {
				next.ServeHTTP(w, r)
				return
			}
			token, ok := bearerToken(r.Header.Get("Authorization"))
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="ticketrush"`)
				httpx.WriteError(w, r, logger, apperr.ErrUnauthenticated)
				return
			}
			p, err := verifier.VerifyAccessToken(token)
			if err != nil {
				w.Header().Set("WWW-Authenticate", `Bearer realm="ticketrush", error="invalid_token"`)
				httpx.WriteError(w, r, logger, err)
				return
			}
			userAttr := slog.String(logging.KeyUserID, p.UserID.String())
			ctx := identity.With(r.Context(), p)
			ctx = logging.With(ctx, userAttr)
			httpx.Annotate(ctx, userAttr) // the access log line too
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// bearerToken extracts the token from "Bearer <token>" (scheme is
// case-insensitive, RFC 7235).
func bearerToken(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}
