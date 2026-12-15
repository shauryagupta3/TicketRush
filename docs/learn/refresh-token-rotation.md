# Refresh-token rotation and reuse detection

## Two tokens, two jobs

| | Access token | Refresh token |
|---|---|---|
| Looks like | A JWT: `header.payload.signature` | 43 random characters |
| Lives | 15 minutes | 30 days |
| Stored by the browser | In memory (JavaScript variable) | `HttpOnly` cookie, invisible to JavaScript |
| Sent with | Every API request (`Authorization: Bearer ...`) | Only `/api/v1/auth/*` requests (cookie path) |
| Checked by | Signature, no database | Database lookup of its SHA-256 hash |
| Revocable | No (expires soon instead) | Yes |

The access token makes every request cheap. The refresh token makes the login long-lived **and** revocable.

## Rotation: each refresh token works once

```
login ──► R1 (family F)
refresh with R1 ──► R2 (family F), R1 marked "rotated"
refresh with R2 ──► R3 (family F), R2 marked "rotated"
```

All tokens from one login share a **family**. Logout revokes the family.

## Reuse detection: catching a thief

Suppose an attacker copied R1. The real user refreshes first and gets R2; R1 is now rotated. When the attacker later presents R1:

```
refresh with R1 (rotated 10 minutes ago)
  ──► reuse detected: revoke family F (R1, R2, R3, ...)
  ──► 401 "Your session has ended"
```

The attacker is out, and so is the user, who simply logs in again. The server cannot tell which party is legitimate, so it ends the login for both. If the attacker refreshes first instead, the user's next refresh is the reuse and triggers the same result.

## The 30-second grace: two tabs

Without a grace period, this happens:

```
tab A: refresh with R1 ──► R2       (R1 rotated)
tab B: refresh with R1 ──► reuse!   (user logged out for no reason)
```

Both tabs read the same cookie before either response came back. So a rotated token presented within `REFRESH_REUSE_GRACE` (30 s) of its rotation is accepted and gets its own new token in the same family. After 30 s, reuse counts as theft.

## Parallel requests: the row lock

Two refreshes of R1 at the exact same moment must not both believe they are first. The refresh transaction starts with:

```sql
SELECT ... FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE;
```

The second request waits for the first to commit, then sees `rotated_at` already set (within grace) and takes the sibling path. `TestRefresh_ParallelRefreshesOfOneToken` runs 10 refreshes of one token at once and checks that all succeed with 10 different new tokens and nothing is revoked.

## A subtle bug avoided

On detected reuse the code must **commit** the revocation and still return an error. Returning the error from inside `WithTx` would roll the revocation back, and the thief would get another try. The service records `reuseDetected = true`, returns `nil` from the transaction (commit), then returns the error. `TestRefresh_ReuseAfterGraceRevokesTheWholeLogin` checks the revocation is really in the database afterwards.

## Why the cookie attributes matter

| Attribute | Stops |
|---|---|
| `HttpOnly` | XSS: injected script cannot read the token |
| `Secure` | Sending it over plain HTTP (except `localhost`, which browsers treat as secure) |
| `SameSite=Strict` | CSRF: another site cannot make the browser send it |
| `Path=/api/v1/auth` | Exposure: the long-lived token is not sent with every API call |
| `Max-Age=2592000` | The cookie outliving the server-side token (both last 30 days) |

## On the frontend

The browser side has its own version of the "two tabs" problem: when the access token expires, every request on the page fails with 401 at the same moment. If each one called `/auth/refresh`, the cookie would be rotated several times in parallel, and all but one of those refreshes would present an already rotated token.

So the client shares one refresh between all of them (`refreshSession()` in `frontend/src/api/client.ts`):

```ts
let refreshInFlight: Promise<boolean> | null = null

export function refreshSession() {
  refreshInFlight ??= doRefresh().finally(() => { refreshInFlight = null })
  return refreshInFlight
}
```

The first caller starts the request; everyone else gets the same promise. When it settles, each failed request is sent again, once, with its original body (copied before it was first sent, because a request body can be read only once). `client.test.ts` fires three parallel requests with an expired token and checks that exactly one refresh happens and all three succeed.

Three more rules keep it safe:

- the refresh itself uses a client **without** this middleware, so a failing refresh cannot trigger another refresh;
- auth endpoints (`/auth/*`) are never retried;
- a network error during refresh keeps the user logged in: being offline is not the same as the session ending.

The access token lives only in memory. After a page load the app calls `/auth/refresh` once (`bootstrapSession`) to get a new one from the cookie, and protected pages wait for that answer before deciding to redirect.

## Where it is in the code

- Rules: `backend/internal/auth/service.go` (`Refresh`, `Logout`, `startSession`)
- SQL: `backend/db/queries/auth.sql` (`LockRefreshToken`, `MarkRefreshTokenRotated`, `RevokeRefreshFamily`)
- Cookie: `backend/internal/auth/cookie.go`
- Tests: `backend/internal/auth/service_test.go` (`TestRefresh_*`, `TestLogout_*`)
- Frontend: `frontend/src/api/client.ts` (`refreshSession`, `authMiddleware`, `bootstrapSession`), tests in `client.test.ts`
