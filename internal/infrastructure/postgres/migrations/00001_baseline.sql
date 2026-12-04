-- +goose Up
-- The account tables as GORM's AutoMigrate left them up to 1.8.0, from when goose took them over: nothing on a
-- database that has them, the starting point on a new one. kipitrek's other tables stay AutoMigrate's.
CREATE TABLE IF NOT EXISTS users (
    id                  uuid PRIMARY KEY,
    email               text,
    name                text NOT NULL DEFAULT '',
    password_hash       text NOT NULL,
    visibility          text NOT NULL DEFAULT 'private',
    language            text NOT NULL DEFAULT '',
    email_verified_at   timestamptz,
    is_admin            boolean NOT NULL DEFAULT false,
    banned_at           timestamptz,
    ban_reason          text NOT NULL DEFAULT '',
    invited_at          timestamptz,
    issuer              text,
    subject             text,
    kipitid_banned      boolean NOT NULL DEFAULT false,
    sessions_revoked_at timestamptz,
    import_owed_at      timestamptz,
    profile_owed_at     timestamptz,
    created_at          timestamptz NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users (email);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_issuer_subject ON users (issuer, subject);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash   text PRIMARY KEY,
    id           uuid NOT NULL DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL CONSTRAINT fk_sessions_user REFERENCES users (id) ON DELETE CASCADE,
    user_agent   text NOT NULL DEFAULT '',
    ip           text NOT NULL DEFAULT '',
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL,
    id_token     text NOT NULL DEFAULT '',
    auth_at      timestamptz,
    admin        boolean NOT NULL DEFAULT false,
    sid          text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions (expires_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_sessions_id ON sessions (id);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions (user_id);

CREATE TABLE IF NOT EXISTS email_verifications (
    user_id    uuid PRIMARY KEY CONSTRAINT fk_email_verifications_user REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_email_verifications_expires_at ON email_verifications (expires_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_email_verifications_token_hash ON email_verifications (token_hash);

CREATE TABLE IF NOT EXISTS password_resets (
    user_id    uuid PRIMARY KEY CONSTRAINT fk_password_resets_user REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_password_resets_expires_at ON password_resets (expires_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_password_resets_token_hash ON password_resets (token_hash);

-- +goose Down
-- The tables were there before goose: going back leaves them.
SELECT 1;
