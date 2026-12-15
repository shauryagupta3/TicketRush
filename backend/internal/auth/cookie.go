package auth

import (
	"net/http"
	"time"
)

// RefreshCookieName is the cookie that carries the refresh token.
const RefreshCookieName = "tr_refresh"

// refreshCookiePath limits the cookie to the auth endpoints: the browser does
// not send the long-lived token with any other request.
const refreshCookiePath = "/api/v1/auth"

// refreshCookie returns the Set-Cookie value for a refresh token.
//
//   - HttpOnly: page JavaScript cannot read it, so an XSS bug cannot steal it.
//   - Secure: only sent over HTTPS (browsers treat http://localhost as secure).
//   - SameSite=Strict: never sent on requests started by another site, which
//     blocks cross-site request forgery against /auth/refresh and /auth/logout.
//   - Path=/api/v1/auth: not sent to the rest of the API.
func refreshCookie(token string, ttl time.Duration, secure bool) string {
	// Secure comes from AUTH_COOKIE_SECURE, which config validation forces on in
	// production; only tests over plain HTTP turn it off.
	c := &http.Cookie{ //nolint:gosec // Secure is configurable, see above
		Name:     RefreshCookieName,
		Value:    token,
		Path:     refreshCookiePath,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	}
	return c.String()
}

// clearedRefreshCookie returns a Set-Cookie value that deletes the cookie.
func clearedRefreshCookie(secure bool) string {
	c := &http.Cookie{ //nolint:gosec // Secure is configurable, see refreshCookie
		Name:     RefreshCookieName,
		Value:    "",
		Path:     refreshCookiePath,
		MaxAge:   -1, // sent as Max-Age=0: delete now
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	}
	return c.String()
}
