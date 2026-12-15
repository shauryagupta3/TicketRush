# 0012. Sessions: short JWT access tokens plus rotating refresh tokens in an HttpOnly cookie

- **Status:** Accepted
- **Date:** 2026-12-15
- **Step:** 05

## Context

Every booking request must know who the caller is, quickly: during a flash sale the hold endpoint is hit thousands of times a minute, and a database lookup per request just to identify the user would compete with the seat transactions. At the same time a login must be revocable (logout, disabled account, stolen token), and the browser must not leave a long-lived credential where page JavaScript can read it.

## Options

1. **Server sessions**: a random session ID in a cookie, looked up in Postgres or Redis on every request. Easy to revoke; one extra lookup per request; Redis would become required for authentication (and Redis may be lost, spec 11.8).
2. **One long-lived JWT**: no lookup, but cannot be revoked before it expires, and if stored in `localStorage` an XSS bug steals it.
3. **Short-lived JWT access token + long-lived opaque refresh token**: the access token (15 min) is checked by signature alone; the refresh token (30 days) lives in an `HttpOnly` cookie, is stored hashed in Postgres, and is exchanged for a new pair.

## Decision

Option 3, with these details:

| Piece | Choice | Why |
|---|---|---|
| Access token | JWT, HS256, 15 min; claims `sub`, `role`, `iss`, `aud`, `iat`, `exp`, `jti` | No database work per request; HS256 because only this service signs and verifies; `jti` makes every token unique |
| Verification | Only HS256 accepted, issuer and audience checked, expiry required, 5 s leeway | Blocks `alg: none` and algorithm confusion; tolerates small clock differences between instances |
| Refresh token | 32 random bytes, base64url; stored as SHA-256 | A database leak exposes no usable tokens; a fast hash is enough for 256 random bits |
| Where it lives | Cookie `tr_refresh`: `HttpOnly; Secure; SameSite=Strict; Path=/api/v1/auth` | Not readable by JavaScript (XSS), never sent cross-site (CSRF), never sent to the rest of the API |
| Rotation | Every refresh returns a new refresh token; the old one is marked rotated | A stolen refresh token is useful only until the real user refreshes |
| Reuse detection | A rotated token presented again after 30 s revokes the whole *family* (every token from that login) | Replay means theft; ending the login stops the attacker and the victim must log in again |
| Grace period | Reuse within 30 s is accepted and issues a sibling token | Two tabs refreshing at the same moment must not log the user out |
| Concurrency | The presented token's row is locked (`SELECT ... FOR UPDATE`) | Parallel refreshes take turns, so reuse is judged correctly |
| Logout | Revokes the family via the cookie; works without an access token | Logging out must work after the access token expired |
| Frontend | Keeps the access token in memory only (step 06) | Nothing long-lived in `localStorage` |

## Consequences

- A request is authenticated by verifying a signature: microseconds, no I/O.
- Revocation takes effect at the next refresh: a revoked or disabled user keeps a working access token for at most 15 minutes. Accepted and documented (spec 16.1).
- Rotating the signing secret logs everyone's access tokens out (they refresh transparently); key rotation with key IDs is future work.
- Old rows accumulate in `refresh_tokens`; a cleanup job comes with the worker (step 13).
- Cookies with `Secure` are sent by browsers to `http://localhost`, so development needs no HTTPS; Go's own cookie jar does not, so API tests set `AUTH_COOKIE_SECURE=false`.

## References

`backend/internal/auth/`, spec 16.1, [learn/refresh-token-rotation.md](../learn/refresh-token-rotation.md), OWASP Session Management and JWT Cheat Sheets, RFC 6750, RFC 6265bis (SameSite), OAuth 2.0 Security BCP (refresh token rotation).
