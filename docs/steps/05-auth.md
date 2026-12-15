# Step 05 — Auth backend

- **Branch:** `step/05-auth`
- **Phase:** 1 (Platform and auth)

## Goal

Accounts and sessions, built through the contract-first pipeline: register, login with lockout, rotating refresh tokens with reuse detection, logout, `/me`, and a bearer-token check that every later protected endpoint gets by declaring `security` in the spec.

## What was built

| Path | Contents |
|---|---|
| `backend/api/openapi.yaml` | `POST /auth/register`, `/auth/login`, `/auth/refresh`, `/auth/logout`, `GET /me`; `bearerAuth` scheme; `tr_refresh` cookie parameter and `Set-Cookie` header; `RegisterRequest`, `LoginRequest`, `Session`, `User` |
| `backend/db/queries/auth.sql` | Login candidate with lock state, atomic failed-login counting and lockout, reset, refresh token insert / lock / rotate / revoke family / revoke by token |
| `backend/internal/auth/` | `password.go` (argon2id, concurrency limit, PHC format, dummy verify), `tokens.go` (JWT with jti; refresh token + SHA-256), `service.go` (rules), `handler.go` (strict handlers, cookies), `middleware.go` (bearer check), `cookie.go`, `errors.go` |
| `backend/internal/platform/identity/` | Principal in the context; `Require(ctx, roles...)` |
| `backend/internal/platform/oapi/` | `AuthRequirements` / `RequiresAuth` from the spec, deny by default |
| `backend/internal/platform/httpx/` | `Annotate`: inner layers add attributes (the user) to the access-log line |
| `backend/internal/platform/config/` | Auth settings with production guards |
| `backend/cmd/api/` | Auth wired in; authentication before validation; failed refresh clears the cookie; API tests for the full session flow |
| `.env.example` | Auth settings (your `.env` got them appended) |
| Docs | ADR-0012, `learn/refresh-token-rotation.md`, `modules/auth.md`, spec 7.2/16.1/16.2/16.3, platform guide, conventions, runbook, architecture |

## Decisions

| Decision | Why | Where |
|---|---|---|
| JWT access (15 min) + rotating opaque refresh token in an HttpOnly, Secure, SameSite=Strict cookie scoped to `/api/v1/auth` | Cheap per-request auth, revocable logins, nothing long-lived readable by JavaScript | ADR-0012 |
| Reuse after 30 s revokes the whole login; within 30 s issues a sibling | Theft detection without logging out users with two tabs | learn/refresh-token-rotation.md |
| Refresh token row locked during refresh | Parallel refreshes take turns and are judged correctly | auth.sql `LockRefreshToken` |
| Same error and same time for unknown email and wrong password (`INVALID_CREDENTIALS`) | No account enumeration through login | service.go, spec 16.3 (new code) |
| Lockout counted in one SQL `UPDATE` | Parallel guesses cannot exceed the limit | auth.sql `RecordFailedLogin` |
| Which operations need a token comes from the spec's `security`; unknown routes are protected | One place to read and review; fails safe | oapi.go, spec tests |
| Other modules read the caller from `platform/identity`, never import `auth` | Keeps module boundaries | modules/auth.md |
| Logout via the cookie, always 204 | Works after the access token expired; idempotent | spec 16.1 |
| Registration always creates customers | Roles are granted by admins (seed in step 07) | openapi.yaml |
| Every access token has a unique `jti` | Two tokens issued in the same second were identical without it (found by a test) | tokens.go |

## Found while building

1. **oapi-codegen's std-http server does not mark secured operations** in the request context (other router flavours do). Security requirements are read from the embedded spec instead, keyed by the route pattern the router records.
2. **Identical access tokens** for two logins within one second (JWT time has 1 s resolution): `TestAuthFlow` caught it; fixed with `jti`.
3. **The access-log line lacked `user_id`** because the access log wraps the auth middleware: added `httpx.Annotate`, now asserted in the API test.
4. **Ambiguous column** in the logout SQL (`refresh_tokens` referenced twice): sqlc refused it at generation time; fixed with aliases.
5. A rotated-token replay must **commit** the family revocation while still returning an error: handled with a flag outside the transaction, and tested by checking the database afterwards.

## How to verify

```powershell
git switch step/05-auth
task check
task api
```

Then follow `docs/runbook.md` section 5b (curl with a cookie jar): register → `/me` → refresh → logout → refresh again (401).

## Results when this step was built

| Check | Result |
|---|---|
| `go test ./...` | 14 packages pass |
| `internal/auth` | 33 tests, none skipped; parallel refresh and parallel failed-login tests pass 10 runs in a row |
| Forged tokens refused | `alg: none`, HS512, wrong secret, tampered role, wrong issuer/audience, no expiry, bad subject, unknown role, future `iat` |
| API tests (real HTTP, cookie jar, every response checked against the spec) | register, `/me` with and without token, invalid token challenge, refresh, logout, refresh after logout, validation errors, `EMAIL_TAKEN`, `INVALID_CREDENTIALS`, lockout with `Retry-After`, cookie cleared on failed refresh |
| `golangci-lint` | 0 issues (cookie `Secure` flag suppression documented) |
| `task check` | pass |
| Manual: `task api` + curl on the Compose database | full flow as above; cookie stored `HttpOnly`, `Secure`, path `/api/v1/auth`; logs show the user on authenticated requests |

## Review checklist

- [ ] `docs/learn/refresh-token-rotation.md` makes sense and you could explain it.
- [ ] `Service.Login` order: lock check → password → disabled check.
- [ ] `Service.Refresh`: every branch (unknown, revoked, expired, reuse after grace, disabled, normal), and that the revocation is committed.
- [ ] Cookie attributes in `cookie.go`.
- [ ] The accepted risks in `modules/auth.md` "Known limits".
- [ ] `INVALID_CREDENTIALS` as a separate code from `UNAUTHENTICATED` (frontend: "wrong password" vs "log in again").

## Known limits

See `docs/modules/auth.md`: up to 15 minutes of access after revocation, lockout can be triggered by others until IP rate limiting (step 27), no token-table cleanup until the worker (step 13), no password reset.

## Follow-ups

- Step 06: frontend foundation (app shell, routing, Tailwind + shadcn, auth store, single-flight refresh, login and register pages).
