package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"
)

// Leaving kipitid (accounts.Kipitid's Leave, Left and Rejoin). That the app left is a row of kipitid_cursors under
// accounts.LeftIssuer of the kipitid left, the table whose locks keep the sync and a leave apart: Leave and Rejoin
// hold it EXCLUSIVE, which ROW SHARE waits for.

// linked is the condition that identities row i is at a provider, not one kept from a kipitid the app left: those sign no
// one in.
func linked(i string) string { return i + ".issuer NOT LIKE '" + accounts.LeftIssuer("%") + "'" }

// leftKipitid is the issuer of the kipitid the app left, "" when it didn't or connected again since. In tx it waits
// for a leave under way to end, and makes the next one wait for tx.
func leftKipitid(tx *gorm.DB) (string, error) {
	// Apart from the read, so that the read sees what the leave it waited for wrote.
	if err := tx.Exec("LOCK TABLE kipitid_cursors IN ROW SHARE MODE").Error; err != nil {
		return "", err
	}
	var issuers []string
	if err := tx.Raw("SELECT issuer FROM kipitid_cursors WHERE issuer LIKE ?", accounts.LeftIssuer("%")).Scan(&issuers).Error; err != nil {
		return "", err
	}
	if len(issuers) == 0 {
		return "", nil
	}
	return strings.TrimPrefix(issuers[0], accounts.LeftIssuer("")), nil
}

// synced runs write, one of kipitid's sync, in a transaction, unless the app left kipitid: ErrLeftKipitid then, as a
// server still running would bring everyone back as new people.
func synced(ctx context.Context, db *gorm.DB, write func(tx *gorm.DB) error) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		left, err := leftKipitid(tx)
		if err != nil {
			return err
		}
		if left != "" {
			return accounts.ErrLeftKipitid
		}
		return write(tx)
	})
}

// LeftKipitid is the issuer of the kipitid the app left, "" when it didn't or connected again since.
func (a *Accounts) LeftKipitid(ctx context.Context) (issuer string, err error) {
	err = a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		issuer, err = leftKipitid(tx)
		return err
	})
	return issuer, err
}

func (a *Accounts) Left(ctx context.Context) (bool, error) {
	issuer, err := a.LeftKipitid(ctx)
	return issuer != "", err
}

// Leave takes the app off kipitid, as accounts.Kipitid says. Friendships, blocks, visibilities and caps stay as they are: who
// sees which hike doesn't change.
func (a *Accounts) Leave(ctx context.Context, issuer, adminID string) error {
	admin, err := uid(adminID)
	if err != nil {
		return err
	}
	kept := accounts.LeftIssuer(issuer)
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("LOCK TABLE kipitid_cursors IN EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := takeBeside(tx, issuer); err != nil {
			return err
		}
		var admins []UserModel
		if err := tx.Raw("SELECT * FROM users WHERE id = ? AND email IS NOT NULL FOR UPDATE", admin).Scan(&admins).Error; err != nil {
			return err
		}
		switch {
		case len(admins) == 0:
			return errNotFound
		case admins[0].KipitidBanned || admins[0].BannedAt != nil:
			return errConflict
		}
		var known bool
		if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM identities WHERE issuer IN (?, ?))", issuer, kept).Scan(&known).Error; err != nil {
			return err
		}
		if !known {
			return accounts.ErrNotOnKipitid
		}
		args := map[string]any{"issuer": issuer, "kept": kept, "admin": admin, "group": accounts.GroupAdmin, "now": time.Now()}
		const theirs = "(SELECT user_id FROM identities WHERE issuer = @issuer)"
		for _, q := range []string{
			"DELETE FROM kipitid_cursors WHERE issuer IN (@issuer, @kept)",
			"INSERT INTO kipitid_cursors (issuer, epoch, seq) VALUES (@kept, '', 0)",
			"DELETE FROM sessions WHERE user_id IN " + theirs,
			"DELETE FROM agents WHERE user_id IN " + theirs,
			"DELETE FROM password_resets WHERE user_id IN " + theirs,
			// kipitid keeps the pictures.
			"UPDATE users SET picture = '' WHERE id IN " + theirs,
			// profile_owed_at with it: coming back dates it anew, for the hikes made meanwhile (Rejoin).
			"UPDATE users SET import_owed_at = NULL, profile_owed_at = NULL WHERE id IN " + theirs,
			// The app's ban from now on, which its admins lift: kipitid's would hold on after them.
			"UPDATE users SET banned_at = COALESCE(banned_at, @now), kipitid_banned = false WHERE kipitid_banned",
			`DELETE FROM user_groups WHERE name = @group
				AND (by_provider OR user_id IN (SELECT id FROM users WHERE banned_at IS NOT NULL))`,
			"INSERT INTO user_groups (user_id, name) VALUES (@admin, @group) ON CONFLICT DO NOTHING",
			"DELETE FROM identities WHERE issuer = @kept AND (user_id IN " + theirs +
				" OR subject IN (SELECT subject FROM identities WHERE issuer = @issuer))",
			"UPDATE identities SET issuer = @kept WHERE issuer = @issuer",
		} {
			if err := tx.Exec(q, args).Error; err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

// takeBeside takes the people kipitid's sync made beside an account an earlier leave kept their subject for, which
// came back to kipitid without linking. As HandOver, but nobody asked for it, so nothing shows to anyone new: the
// account keeps its own profile, a friend made at kipitid since becomes a request to accept, and a tag shows the hike
// to no one through the account.
func takeBeside(tx *gorm.DB, issuer string) error {
	var beside []struct{ Person, Account uuid.UUID }
	if err := tx.Raw(`SELECT p.id AS person, k.user_id AS account FROM identities k
		JOIN identities i ON i.issuer = ? AND i.subject = k.subject AND i.user_id <> k.user_id
		JOIN users p ON p.id = i.user_id AND p.email IS NULL
		WHERE k.issuer = ?`, issuer, accounts.LeftIssuer(issuer)).Scan(&beside).Error; err != nil {
		return err
	}
	for _, b := range beside {
		them := fmt.Sprintf(other, "f", "@from")
		for _, q := range []string{
			`UPDATE friendships f SET
				requester_id = CASE WHEN f.accepted_at IS NULL AND f.requester_id = @from THEN @to ELSE ` + them + ` END,
				addressee_id = CASE WHEN f.accepted_at IS NULL AND f.requester_id = @from THEN f.addressee_id ELSE @to END,
				accepted_at = NULL
				WHERE (f.requester_id = @from OR f.addressee_id = @from) AND ` + them + ` <> @to
				AND NOT EXISTS (SELECT 1 FROM friendships a WHERE (a.requester_id = @to OR a.addressee_id = @to)
					AND ` + fmt.Sprintf(other, "a", "@to") + ` = ` + them + `)`,
			moveBlocks,
			endBlocked,
			`UPDATE hike_participants p SET user_id = @to, visibility = 'private' WHERE p.user_id = @from
				AND NOT EXISTS (SELECT 1 FROM hike_participants q WHERE q.hike_id = p.hike_id AND q.user_id = @to)
				AND NOT EXISTS (SELECT 1 FROM hikes h WHERE h.id = p.hike_id AND h.user_id = @to)`,
			`UPDATE users t SET kipitid_banned = t.kipitid_banned OR f.kipitid_banned, banned_at = COALESCE(t.banned_at, f.banned_at),
				ban_reason = CASE WHEN t.banned_at IS NULL THEN f.ban_reason ELSE t.ban_reason END
				FROM users f WHERE t.id = @to AND f.id = @from`,
			"DELETE FROM users WHERE id = @from",
		} {
			if err := tx.Exec(q, map[string]any{"from": b.Person, "to": b.Account}).Error; err != nil {
				return mapErr(err)
			}
		}
	}
	return nil
}

// Rejoin gives issuer back the identities Leave kept, but for the accounts with a way in of their own since. They owe
// kipitid their profile from now: what they made until then shows to no one new when kipitid's is wider (UpsertUser).
func (a *Accounts) Rejoin(ctx context.Context, issuer string) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("LOCK TABLE kipitid_cursors IN EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM kipitid_cursors WHERE issuer LIKE ?", accounts.LeftIssuer("%")).Error; err != nil {
			return err
		}
		// One whose subject or account is at issuer already, from a sign-in the leave raced, stays kept: moving it would
		// fail every start.
		return tx.Exec(`WITH back AS (UPDATE identities i SET issuer = @issuer FROM users u
				WHERE i.issuer = @kept AND u.id = i.user_id AND u.password_hash = ''
				AND NOT EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id = u.id)
				AND NOT EXISTS (SELECT 1 FROM identities o WHERE o.issuer = @issuer AND (o.subject = i.subject OR o.user_id = i.user_id))
				RETURNING i.user_id)
			UPDATE users SET profile_owed_at = now(), import_owed_at = CASE WHEN email IS NOT NULL THEN now() END
				WHERE id IN (SELECT user_id FROM back)`,
			map[string]any{"issuer": issuer, "kept": accounts.LeftIssuer(issuer)}).Error
	})
}

// SyncedFriendships is the friendships and blocks as kipitid's sync writes them: not once the app left kipitid, while the app's
// own changes go on.
type SyncedFriendships struct{ *FriendshipRepository }

func (r SyncedFriendships) CreateFriendship(ctx context.Context, f social.Friendship) error {
	return synced(ctx, r.db, func(tx *gorm.DB) error { return NewFriendshipRepository(tx).CreateFriendship(ctx, f) })
}

func (r SyncedFriendships) AcceptFriendship(ctx context.Context, requesterID, addresseeID string, at time.Time) error {
	return synced(ctx, r.db, func(tx *gorm.DB) error {
		return NewFriendshipRepository(tx).AcceptFriendship(ctx, requesterID, addresseeID, at)
	})
}

func (r SyncedFriendships) DeleteFriendship(ctx context.Context, a, b string) error {
	return synced(ctx, r.db, func(tx *gorm.DB) error { return NewFriendshipRepository(tx).DeleteFriendship(ctx, a, b) })
}

func (r SyncedFriendships) CreateBlock(ctx context.Context, b social.Block) error {
	return synced(ctx, r.db, func(tx *gorm.DB) error { return NewFriendshipRepository(tx).CreateBlock(ctx, b) })
}

func (r SyncedFriendships) DeleteBlock(ctx context.Context, blockerID, blockedID string) error {
	return synced(ctx, r.db, func(tx *gorm.DB) error { return NewFriendshipRepository(tx).DeleteBlock(ctx, blockerID, blockedID) })
}
