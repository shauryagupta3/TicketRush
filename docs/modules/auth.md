# Module: auth

Accounts, login, sessions and the bearer-token check for every protected endpoint.

- **Code:** `backend/internal/auth/`
- **Owns tables:** `users`, `refresh_tokens` (migrations 000001, 000002)
- **Queries:** `backend/db/queries/auth.sql` → `internal/auth/authdb`
- **Decisions:** ADR-0012 (token design)
- **Spec:** 6.1 (tables), 16.1 (authentication), 16.3 (errors)

## Endpoints

| Operation | Security | Success | Errors |
|---|---|---|---|
| `POST /auth/register` | public | 201 `Session` + cookie | `VALIDATION_FAILED`, `EMAIL_TAKEN` |
| `POST /auth/login` | public | 200 `Session` + cookie | `INVALID_CREDENTIALS`, `ACCOUNT_LOCKED` (+`Retry-After`), `ACCOUNT_DISABLED` |
| `POST /auth/refresh` | refresh cookie | 200 `Session` + new cookie | `UNAUTHENTICATED` (cookie cleared), `ACCOUNT_DISABLED` |
| `POST /auth/logout` | refresh cookie | 204, cookie cleared | none (always succeeds) |
| `GET /me` | bearer | 200 `User` | `UNAUTHENTICATED` |

`Session` = `{access_token, token_type: "Bearer", expires_in, user}`. The refresh token is only ever in the `tr_refresh` cookie.

## Files

| File | Contents |
|---|---|
| `handler.go` | Strict handlers: API types ↔ service; sets cookies |
| `service.go` | Business rules: register, login with lockout, refresh rotation, logout, me |
| `password.go` | argon2id hashing with a concurrency limit; PHC format |
| `tokens.go` | JWT access tokens; refresh token generation and hashing |
| `cookie.go` | The refresh cookie and its attributes |
| `middleware.go` | `Authenticate`: bearer check on operations whose spec requires it |
| `errors.go` | The module's API errors |

## Rules and how they are enforced

| Rule | Where | Test |
|---|---|---|
| Emails are unique regardless of case and spaces | `normalizeEmail` + unique index `users_email_lower_key` | `TestRegister_RejectsTakenEmailInAnyCase` |
| Passwords: 10–128 characters, no composition rules | OpenAPI schema | `TestAuthErrors/short_password` |
| Passwords stored with argon2id (19 MiB, t=2, p=1) | `password.go` | `TestHasher_*` |
| At most `2 × CPU` hashes at once; others wait 2 s then `SERVICE_BUSY` | `Hasher.acquire` | `TestHasher_BusyWhenAllSlotsAreTaken` |
| Wrong password and unknown email are indistinguishable (same error, same time) | `Login` + `VerifyDummy` | `TestLogin_WrongPasswordAndUnknownEmailLookTheSame` |
| 5 consecutive failures lock for 15 min; counted atomically | `RecordFailedLogin` SQL | `TestLogin_LocksAfterMaxFailures`, `TestLogin_ParallelFailuresAreAllCounted` |
| A locked account is refused before the password is checked | `Login` | same |
| A disabled account is revealed only to someone who knows the password | `Login` | `TestLogin_DisabledAccount` |
| Refresh tokens rotate; reuse after 30 s revokes the login | `Refresh` | `TestRefresh_*` |
| Only HS256 tokens with our issuer and audience are accepted | `TokenIssuer.Verify` | `TestTokenIssuer_RejectsForgedOrForeignTokens` |
| Unknown routes require authentication | `oapi.RequiresAuth` | `TestRequiresAuth_DeniesByDefault` |

## How other modules use it

They do not import `auth`. They read the caller from the context:

```go
p, err := identity.Require(ctx)                        // any logged-in user
p, err := identity.Require(ctx, identity.RoleOrganizer) // only organizers
```

`identity.Require` returns `UNAUTHENTICATED` or `FORBIDDEN` as appropriate. Whether an operation needs a logged-in user at all is declared in the OpenAPI spec (`security`); role checks are made in the module's service.

Trusted callers (commands, not HTTP handlers) have two more methods on `*auth.Service` (step 07): `CreateUser(ctx, email, password, role)` creates an account with any role, with the same normalization and hashing as registration and without starting a session; `UserByEmail(ctx, email)` finds one (`ErrUserNotFound` otherwise). `cmd/seed` uses them; registration through the API still creates customers only.

## Configuration

`JWT_SECRET` (required, ≥ 32 bytes; the `.env.example` value is refused in production), `ACCESS_TOKEN_TTL` (15m), `REFRESH_TOKEN_TTL` (720h), `REFRESH_REUSE_GRACE` (30s), `LOGIN_MAX_FAILURES` (5), `LOGIN_LOCKOUT` (15m), `AUTH_COOKIE_SECURE` (true; must be true in production).

## Known limits

- An access token stays valid up to 15 minutes after logout, account disabling or role change (ADR-0012).
- Lockout per account lets an attacker lock someone out by guessing their email; per-IP login rate limiting arrives in step 27.
- Expired and revoked `refresh_tokens` rows are not cleaned up yet (worker, step 13).
- No password reset or email verification (out of scope; no real email provider).
- Admins and organizers are created by the seed command (`task seed`, through `CreateUser`); there is no admin UI for roles until step 31.
