-- +goose Up
-- The person's id at kipitid, which their generated avatar is drawn from in every app; '' for an account not of its world.
ALTER TABLE users ADD COLUMN avatar_id text NOT NULL DEFAULT '';
-- The sync only brings who changes: whoever it reached already gets theirs here. Only kipitid has a cursor: another
-- provider's subject can be an email, and others see this.
-- +goose StatementBegin
DO $$ BEGIN
    IF to_regclass('kipitid_cursors') IS NOT NULL THEN
        UPDATE users u SET avatar_id = i.subject FROM identities i JOIN kipitid_cursors c ON c.issuer = i.issuer
        WHERE i.user_id = u.id AND i.issuer NOT LIKE 'left:%';
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE users DROP COLUMN avatar_id;
