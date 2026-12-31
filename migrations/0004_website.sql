-- Stage 5 (Website): sign-in sessions.
--
-- The cookie holds a random token; only its SHA-256 is stored, so a leaked
-- database cannot be used to sign in. Deleting a user deletes their sessions.

CREATE TABLE sessions (
    token_hash BYTEA       PRIMARY KEY,
    user_id    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
