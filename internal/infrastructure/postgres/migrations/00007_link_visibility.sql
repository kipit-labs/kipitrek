-- +goose Up
-- What the person kipitid's sync had made showed at kipitid when an account took their place, until the link is settled.
ALTER TABLE users ADD COLUMN link_visibility text;
-- 2.7.0 didn't keep it: accounts linked with it still wait for kipitid's visibility. An empty epoch makes the next sync
-- take a snapshot, which has it. Not with a link still owed: a snapshot drops the friendships kipitid doesn't have yet.
-- +goose StatementBegin
DO $$ BEGIN
    IF to_regclass('kipitid_cursors') IS NOT NULL THEN
        UPDATE kipitid_cursors c SET epoch = '' WHERE issuer NOT LIKE 'left:%'
            AND NOT EXISTS (SELECT 1 FROM users WHERE import_owed_at IS NOT NULL)
            AND EXISTS (SELECT 1 FROM users u JOIN identities i ON i.user_id = u.id
                WHERE i.issuer = c.issuer AND u.kipitid_visibility IS NULL);
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE users DROP COLUMN link_visibility;
