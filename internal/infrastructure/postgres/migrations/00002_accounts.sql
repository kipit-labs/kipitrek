-- +goose Up
-- The accounts become the shared accounts module's (kipitid's accounts): groups, identities, passkeys, second factors,
-- invites, sign-ups waiting for their email, the audit log. Accounts, passwords, kipitid links and owed links, bans,
-- sign-outs, admins and reset links carry over; an invite from before stays what it was, an account with a reset link.
-- Sessions don't (their shape changed): everyone signs in again.

-- 1.8.0 refused to sign in an account until its email was verified (with email on); the module never checks, so a
-- sign-up made with someone else's email would come alive. Those that never verified and hold nothing of their own go:
-- their owner signs up again.
-- A new database has no hikes yet (AutoMigrate makes them after goose), nor anyone to delete.
-- +goose StatementBegin
DO $$
BEGIN
    IF to_regclass('hikes') IS NOT NULL THEN
        DELETE FROM users u WHERE u.email_verified_at IS NULL AND NOT u.is_admin AND u.subject IS NULL
            AND EXISTS (SELECT 1 FROM email_verifications v WHERE v.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM password_resets r WHERE r.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM hikes h WHERE h.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM hike_participants p WHERE p.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM hike_kudos k WHERE k.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM hike_comments c WHERE c.user_id = u.id)
            AND NOT EXISTS (SELECT 1 FROM friendships f WHERE u.id IN (f.requester_id, f.addressee_id));
    END IF;
END $$;
-- +goose StatementEnd

-- Admins are the 'admin' group.
CREATE TABLE user_groups (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name    text NOT NULL,
    PRIMARY KEY (user_id, name)
);
CREATE INDEX user_groups_name ON user_groups (name);
INSERT INTO user_groups (user_id, name) SELECT id, 'admin' FROM users WHERE is_admin;
ALTER TABLE users DROP COLUMN is_admin;

-- A person at the sign-in provider (kipitid), (issuer, subject), linked to an account; the people of kipitid not on
-- kipitrek yet have one too. An account had at most one: it keeps it, under the account's id.
CREATE TABLE identities (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    issuer       text NOT NULL,
    subject      text NOT NULL,
    -- What the provider last said, for the person to tell their identities apart; never trusted.
    email        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    UNIQUE (issuer, subject)
);
CREATE INDEX identities_user_id ON identities (user_id);
INSERT INTO identities (id, user_id, issuer, subject, email, created_at)
    SELECT id, id, issuer, subject, coalesce(email, ''), created_at FROM users WHERE subject IS NOT NULL;
DROP INDEX idx_users_issuer_subject;
ALTER TABLE users DROP COLUMN issuer, DROP COLUMN subject;

-- An invite from before is its account, waiting for the password its reset link sets.
ALTER TABLE users DROP COLUMN invited_at;
-- The authenticator app's key, sealed, '' while TOTP is off, and the last time step a code was accepted for.
ALTER TABLE users ADD COLUMN totp_secret text NOT NULL DEFAULT '', ADD COLUMN totp_step bigint NOT NULL DEFAULT 0;
-- Usernames are off in kipitrek: the module's storage keeps them all the same. usernames keeps each name an account
-- ever held, with that account, so a name never passes to someone else.
ALTER TABLE users ADD COLUMN username text;
CREATE UNIQUE INDEX users_username ON users (username) WHERE username IS NOT NULL;
CREATE TABLE usernames (
    name       text PRIMARY KEY,
    user_id    uuid NOT NULL,
    claimed_at timestamptz NOT NULL
);

-- Only a SHA-256 of the session token is stored; id names it and grants nothing. amr is how it signed in
-- (space-separated), mfa_at when a second factor last passed, confirmed_at when an account with no password last
-- proved it's them at the provider; id_token, sid and admin are the provider's sign-in.
DROP TABLE sessions;
CREATE TABLE sessions (
    id           text PRIMARY KEY,
    token_hash   text NOT NULL UNIQUE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_agent   text NOT NULL DEFAULT '',
    ip           text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    amr          text NOT NULL DEFAULT '',
    mfa_at       timestamptz,
    confirmed_at timestamptz,
    id_token     text NOT NULL DEFAULT '',
    sid          text NOT NULL DEFAULT '',
    admin        boolean NOT NULL DEFAULT false
);
CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- The other accounts sign in without their email verified: a sign-up with email on is verified before its account
-- exists.
DROP TABLE email_verifications;

-- A key on a device or in a password manager. credential is go-webauthn's record of it (JSON); synced is a key the
-- device may back up or sync, which counts as a software key.
CREATE TABLE passkeys (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text NOT NULL,
    credential_id text NOT NULL UNIQUE,
    credential    bytea NOT NULL,
    synced        boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL,
    last_used_at  timestamptz
);
CREATE INDEX passkeys_user_id ON passkeys (user_id);

-- Single-use codes for when the second factors are lost; only a SHA-256 of each is stored.
CREATE TABLE recovery_codes (
    user_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash text NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

-- A link to join, for an email, from an admin; only a SHA-256 of its token is stored. emailed: accepting it then
-- verifies the email. opened_at: when its page first showed it.
CREATE TABLE invites (
    id         uuid PRIMARY KEY,
    token_hash text NOT NULL UNIQUE,
    email      text NOT NULL,
    created_by uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    emailed    boolean NOT NULL DEFAULT false,
    opened_at  timestamptz
);

-- A recovery link removes the account's second factors.
ALTER TABLE password_resets ADD COLUMN recovery boolean NOT NULL DEFAULT false;

-- A sign-up waiting for its email to be verified; only a SHA-256 of the link's token is stored.
CREATE TABLE signups (
    token_hash    text PRIMARY KEY,
    email         text NOT NULL UNIQUE,
    name          text NOT NULL,
    username      text NOT NULL DEFAULT '',
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL
);

-- Security events. Emails are copied in, with no foreign key: the log outlives the accounts. net is the IP, or an
-- IPv6 address's /64: the sign-in lock counts by email and net. id orders them.
CREATE TABLE audit_events (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at         timestamptz NOT NULL,
    kind       text NOT NULL,
    email      text NOT NULL DEFAULT '',
    actor      text NOT NULL DEFAULT '',
    ip         text NOT NULL DEFAULT '',
    net        text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    detail     text NOT NULL DEFAULT ''
);
CREATE INDEX audit_events_email_kind_at ON audit_events (email, kind, at);
CREATE INDEX audit_events_kind ON audit_events (kind, id);
CREATE INDEX audit_events_net ON audit_events (net, id);
CREATE INDEX audit_events_email_lower ON audit_events (lower(email), id);
CREATE INDEX audit_events_actor_lower ON audit_events (lower(actor), id);

-- +goose Down
-- Sessions, passkeys, second factors, invites made since, usernames, the audit log and sign-ups waiting for their email
-- go; reset links and the rest of the accounts stay.
DROP TABLE audit_events;
DROP TABLE signups;
ALTER TABLE password_resets DROP COLUMN recovery;
DROP TABLE invites;
DROP TABLE recovery_codes;
DROP TABLE passkeys;

CREATE TABLE email_verifications (
    user_id    uuid PRIMARY KEY CONSTRAINT fk_email_verifications_user REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX idx_email_verifications_expires_at ON email_verifications (expires_at);
CREATE UNIQUE INDEX idx_email_verifications_token_hash ON email_verifications (token_hash);

DROP TABLE sessions;
CREATE TABLE sessions (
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
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);
CREATE UNIQUE INDEX idx_sessions_id ON sessions (id);
CREATE INDEX idx_sessions_user_id ON sessions (user_id);

DROP TABLE usernames;
ALTER TABLE users DROP COLUMN username, DROP COLUMN totp_step, DROP COLUMN totp_secret;
-- An account with no password, no identity, no hikes and a reset link was an invite (one with hikes signs in with a
-- passkey, which goes: its reset link is its way back).
ALTER TABLE users ADD COLUMN invited_at timestamptz;
UPDATE users SET invited_at = created_at WHERE password_hash = '' AND email IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM identities WHERE identities.user_id = users.id)
    AND NOT EXISTS (SELECT 1 FROM hikes WHERE hikes.user_id = users.id)
    AND EXISTS (SELECT 1 FROM password_resets WHERE password_resets.user_id = users.id);

ALTER TABLE users ADD COLUMN issuer text, ADD COLUMN subject text;
UPDATE users SET issuer = i.issuer, subject = i.subject
    FROM (SELECT DISTINCT ON (user_id) user_id, issuer, subject FROM identities ORDER BY user_id, created_at, id) AS i
    WHERE i.user_id = users.id;
CREATE UNIQUE INDEX idx_users_issuer_subject ON users (issuer, subject);
DROP TABLE identities;

ALTER TABLE users ADD COLUMN is_admin boolean NOT NULL DEFAULT false;
UPDATE users SET is_admin = true WHERE id IN (SELECT user_id FROM user_groups WHERE name = 'admin');
DROP TABLE user_groups;
