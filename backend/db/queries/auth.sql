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
