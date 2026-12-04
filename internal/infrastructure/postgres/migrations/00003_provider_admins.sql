-- +goose Up
-- An admin group held through the home provider (kipitid's groups claim) is marked: the provider takes it back, and
-- it never counts as the own admin the app needs. The admins with a kipitid identity held it through kipitid (every
-- identity is kipitid's), and nothing tells which of them were made admin here: all become the provider's, unless
-- that leaves no own admin; the oldest admin then stays own.
ALTER TABLE user_groups ADD COLUMN by_provider boolean NOT NULL DEFAULT false;
UPDATE user_groups SET by_provider = true
WHERE name = 'admin' AND EXISTS (SELECT 1 FROM identities i WHERE i.user_id = user_groups.user_id);
UPDATE user_groups SET by_provider = false
WHERE name = 'admin'
  AND NOT EXISTS (SELECT 1 FROM user_groups o WHERE o.name = 'admin' AND NOT o.by_provider)
  AND user_id = (SELECT o.user_id FROM user_groups o JOIN users u ON u.id = o.user_id
                 WHERE o.name = 'admin' ORDER BY u.created_at, u.id LIMIT 1);

-- +goose Down
ALTER TABLE user_groups DROP COLUMN by_provider;
