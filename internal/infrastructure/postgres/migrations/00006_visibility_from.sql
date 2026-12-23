-- +goose Up
-- visibility stays the one in force. kipitid_visibility is the last one kipitid gave, NULL until its first sync after the
-- account is linked. visibility_from is whose choice it is: 'kipitid', followed; 'link', kept when the account was linked,
-- which kipitid can only make stricter; 'app', picked here, which kipitid doesn't change.
ALTER TABLE users ADD COLUMN kipitid_visibility text, ADD COLUMN visibility_from text NOT NULL DEFAULT 'kipitid'
    CHECK (visibility_from IN ('kipitid', 'link', 'app'));
-- Whoever a sync reached already has kipitid's. Not those still waiting for it, whose own may be narrower. A new
-- database has no kipitid_cursors yet (it comes with kipitrek's own models), and no one.
-- profile_owed_at, from when linking capped each hike, isn't read or written after this.
-- +goose StatementBegin
DO $$ BEGIN
    IF to_regclass('kipitid_cursors') IS NOT NULL THEN
        UPDATE users u SET kipitid_visibility = visibility WHERE profile_owed_at IS NULL AND EXISTS (
            SELECT 1 FROM identities i JOIN kipitid_cursors c ON c.issuer = i.issuer
            WHERE i.user_id = u.id AND i.issuer NOT LIKE 'left:%');
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE users DROP COLUMN kipitid_visibility, DROP COLUMN visibility_from;
