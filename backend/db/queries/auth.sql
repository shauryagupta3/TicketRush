-- name: CreateUser :one
-- CreateUser inserts a user. A duplicate email (any letter case) violates
-- users_email_lower_key.
INSERT INTO users (email, password_hash, role)
VALUES (sqlc.arg(email), sqlc.arg(password_hash), sqlc.arg(role))
RETURNING *;

-- name: GetUserByEmail :one
-- GetUserByEmail finds a user regardless of letter case, using the unique
-- index users_email_lower_key.
SELECT * FROM users
WHERE lower(email) = lower(sqlc.arg(email));

-- name: GetUserByID :one
-- GetUserByID finds a user by primary key.
SELECT * FROM users
WHERE id = sqlc.arg(id);

-- name: GetLoginCandidate :one
-- GetLoginCandidate finds a user for login and reports, by the database
-- clock, whether the account is locked right now.
SELECT
    id, email, password_hash, role, disabled_at, created_at, locked_until,
    (locked_until IS NOT NULL AND locked_until > now())::boolean AS locked
FROM users
WHERE lower(email) = lower(sqlc.arg(email));

-- name: RecordFailedLogin :one
-- RecordFailedLogin counts one failed login atomically (parallel attempts
-- cannot lose a count). The attempt that reaches max_failures locks the
-- account for lockout_seconds and resets the count, so after the lock the
-- user gets max_failures fresh attempts.
-- Locks: the users row (only auth writes it; outside the booking lock order).
UPDATE users SET
    failed_logins = CASE WHEN failed_logins + 1 >= sqlc.arg(max_failures)::integer
                         THEN 0 ELSE failed_logins + 1 END,
    locked_until  = CASE WHEN failed_logins + 1 >= sqlc.arg(max_failures)::integer
                         THEN now() + make_interval(secs => sqlc.arg(lockout_seconds)::double precision)
                         ELSE locked_until END,
    updated_at    = now()
WHERE id = sqlc.arg(id)
RETURNING failed_logins, locked_until, (locked_until IS NOT NULL AND locked_until > now())::boolean AS locked;

-- name: ResetFailedLogins :exec
-- ResetFailedLogins clears the failure count and any expired lock after a
-- successful login. Writes nothing when there is nothing to clear.
UPDATE users SET failed_logins = 0, locked_until = NULL, updated_at = now()
WHERE id = sqlc.arg(id) AND (failed_logins <> 0 OR locked_until IS NOT NULL);

-- name: InsertRefreshToken :exec
-- InsertRefreshToken stores the hash of a new refresh token.
INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
VALUES (
    sqlc.arg(user_id), sqlc.arg(family_id), sqlc.arg(token_hash),
    now() + make_interval(secs => sqlc.arg(ttl_seconds)::double precision)
);

-- name: LockRefreshToken :one
-- LockRefreshToken finds a presented refresh token and locks its row, so
-- parallel refreshes with the same token run one after another. Reports, by
-- the database clock, whether it expired and whether it was rotated within
-- the last grace_seconds (two tabs refreshing at once).
-- Locks: one refresh_tokens row (outside the booking lock order).
SELECT
    id, user_id, family_id, rotated_at, revoked_at,
    (expires_at <= now())::boolean AS expired,
    (rotated_at IS NOT NULL
        AND rotated_at > now() - make_interval(secs => sqlc.arg(grace_seconds)::double precision))::boolean AS rotated_within_grace
FROM refresh_tokens
WHERE token_hash = sqlc.arg(token_hash)
FOR UPDATE;

-- name: MarkRefreshTokenRotated :exec
-- MarkRefreshTokenRotated records the first exchange of a refresh token.
UPDATE refresh_tokens SET rotated_at = now()
WHERE id = sqlc.arg(id) AND rotated_at IS NULL;

-- name: RevokeRefreshFamily :execrows
-- RevokeRefreshFamily ends every session token issued from one login.
UPDATE refresh_tokens SET revoked_at = now()
WHERE family_id = sqlc.arg(family_id) AND revoked_at IS NULL;

-- name: RevokeRefreshFamilyByToken :execrows
-- RevokeRefreshFamilyByToken ends the login that the presented token belongs
-- to (logout). Unknown tokens revoke nothing.
UPDATE refresh_tokens AS family SET revoked_at = now()
WHERE family.revoked_at IS NULL
  AND family.family_id = (
      SELECT presented.family_id FROM refresh_tokens AS presented
      WHERE presented.token_hash = sqlc.arg(token_hash)
  );
