-- +goose Up
-- The AI agents people connected (the accounts module's): scopes is space-separated. They go with their account, and
-- their tokens with them.
CREATE TABLE agents (
    id           text PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_id    text NOT NULL,
    name         text NOT NULL,
    host         text NOT NULL,
    scopes       text NOT NULL,
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    expires_at   timestamptz NOT NULL
);
CREATE INDEX agents_user ON agents (user_id);

-- used_at: a refresh token already traded.
CREATE TABLE agent_tokens (
    token_hash text PRIMARY KEY,
    agent_id   text NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    refresh    boolean NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX agent_tokens_agent ON agent_tokens (agent_id);

-- +goose Down
DROP TABLE agent_tokens;
DROP TABLE agents;
