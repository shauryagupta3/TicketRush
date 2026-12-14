-- Users and their roles (docs/spec.md section 6.1).
-- Constraint names are explicit so code can recognise which rule a
-- violation broke (for example users_email_lower_key → EMAIL_TAKEN).

CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    role          text        NOT NULL DEFAULT 'customer',
    failed_logins integer     NOT NULL DEFAULT 0,
    locked_until  timestamptz,
    disabled_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT users_role_check CHECK (role IN ('customer', 'organizer', 'admin')),
    CONSTRAINT users_failed_logins_check CHECK (failed_logins >= 0),
    CONSTRAINT users_email_check CHECK (email = btrim(email) AND length(email) BETWEEN 3 AND 254)
);

-- Email is unique regardless of case: Alice@x.com and alice@x.com are one account.
CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email));
