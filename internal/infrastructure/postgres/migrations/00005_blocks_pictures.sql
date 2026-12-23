-- +goose Up
-- Who blocked whom (the social module's). A block goes one way, and hides both from each other.
CREATE TABLE blocks (
    blocker_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    blocked_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (blocker_id, blocked_id)
);
CREATE INDEX blocks_blocked ON blocks (blocked_id);

-- The version of the person's picture at kipitid, which keeps the picture itself; '' without one.
ALTER TABLE users ADD COLUMN picture text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN picture;
DROP TABLE blocks;
