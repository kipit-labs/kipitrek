package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// People is the copy of kipitid's people (client.People): a user for every person of its world, by issuer and
// subject, with no email until they sign in here. Its friendships go through SyncedFriendships. It
// writes nothing once the app left kipitid (synced).
type People struct {
	db     *gorm.DB
	issuer string
}

func NewPeople(db *gorm.DB, issuer string) *People { return &People{db: db, issuer: issuer} }

// of is the condition that column holds the user id of issuer @issuer's subject @subject.
func of(column string) string {
	return column + " IN (SELECT user_id FROM identities WHERE issuer = @issuer AND subject = @subject)"
}

// UpsertUser makes or updates the user of u.Subject; a visibility kipitrek doesn't know is private, and a language
// it doesn't know (or none) leaves the user's as it was, none for a new one. The first profile of an account that owed kipitid its
// own (profile_owed_at) keeps the hikes that followed it at the account's visibility when kipitid's is wider.
func (p *People) UpsertUser(ctx context.Context, u client.User) error {
	lang := domain.Language(u.Language)
	if !lang.Valid() {
		lang = ""
	}
	vis := u.Visibility
	if !vis.Valid() {
		vis = social.VisibilityPrivate
	}
	args := map[string]any{"issuer": p.issuer, "subject": u.Subject, "name": u.Name, "visibility": string(vis),
		"language": string(lang), "banned": u.Banned, "picture": u.Picture}
	return synced(ctx, p.db, func(tx *gorm.DB) error {
		// Locked first: a link, or a hike or tag added meanwhile, waits for the caps (foreign keys lock it too).
		var ids []uuid.UUID
		if err := tx.Raw("SELECT id FROM users WHERE "+of("id")+" FOR UPDATE", args).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			id := uuid.New()
			if err := tx.Create(&UserModel{ID: id, Name: u.Name, Visibility: string(vis), Language: string(lang),
				KipitidBanned: u.Banned, Picture: u.Picture, CreatedAt: time.Now()}).Error; err != nil {
				return err
			}
			_, err := insertIdentity(tx, accounts.ExternalIdentity{UserID: id.String(), Issuer: p.issuer, Subject: u.Subject})
			return err
		}
		if err := keepHikes(tx, of("u.id")+" AND u.profile_owed_at IS NOT NULL", vis, args); err != nil {
			return err
		}
		return tx.Exec(`UPDATE users SET name = @name, visibility = @visibility, language = COALESCE(NULLIF(@language, ''), language),
			kipitid_banned = @banned, picture = @picture, profile_owed_at = NULL WHERE `+of("id"), args).Error
	})
}

// keepHikes caps, at their visibility, the hikes of the users who match who (a condition on u), and their part in
// the hikes they are tagged on, when v, kipitid's about to replace it, is wider: they show to no one new. A cap only
// narrows (domain.Hike.Visibility). A user owing their profile has only what came before the mark capped: since,
// their visibility here was kipitid's already.
func keepHikes(tx *gorm.DB, who string, v social.Visibility, args map[string]any) error {
	args["kipitid"] = string(v)
	wider := "array_position(" + visibilities + ", u.visibility) < array_position(" + visibilities + ", CAST(@kipitid AS text))"
	for _, q := range []string{
		`UPDATE hikes h SET visibility = ` + stricter("h.visibility", "u.visibility") + ` FROM users u
			WHERE h.user_id = u.id AND h.created_at <= COALESCE(u.profile_owed_at, h.created_at) AND ` + who + ` AND ` + wider,
		`UPDATE hike_participants hp SET visibility = ` + stricter("hp.visibility", "u.visibility") + ` FROM users u
			WHERE hp.user_id = u.id AND hp.created_at <= COALESCE(u.profile_owed_at, hp.created_at) AND ` + who + ` AND ` + wider,
	} {
		if err := tx.Exec(q, args).Error; err != nil {
			return err
		}
	}
	return nil
}

// OweProfiles makes the accounts signed in at the issuer before the first sync (none saved yet) owe kipitid their
// profile, before anything pulls: the first snapshot replaces it, and must keep their hikes from showing to more
// people (UpsertUser).
func (p *People) OweProfiles(ctx context.Context) error {
	return p.db.WithContext(ctx).Exec(`UPDATE users SET profile_owed_at = COALESCE(profile_owed_at, ?)
		WHERE id IN (SELECT user_id FROM identities WHERE issuer = ?) AND email IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM kipitid_cursors WHERE issuer = ?)`, time.Now(), p.issuer, p.issuer).Error
}

// DeleteUser deletes the user and, through cascading foreign keys, their data, as deleting an account does.
func (p *People) DeleteUser(ctx context.Context, subject string) error {
	return synced(ctx, p.db, func(tx *gorm.DB) error {
		return tx.Exec("DELETE FROM users WHERE "+of("id"), map[string]any{"issuer": p.issuer, "subject": subject}).Error
	})
}

// RevokeSessions ends the sessions made before before; a session from a sign-in at kipitid is dated when kipitid
// signed in, so one held in the link step past the sign-out starts after it. With a sid, only those signed in from
// that kipitid session, and those that recorded none (from before sids were kept, or local ones). With "", all of
// them, and before is kept for the sign-ins to come (domain.User.SessionsRevokedAt): a sid's isn't, or it would
// refuse the person's other kipitid sessions.
func (p *People) RevokeSessions(ctx context.Context, subject, sid string, before time.Time) error {
	return synced(ctx, p.db, func(tx *gorm.DB) error {
		args := map[string]any{"at": before, "issuer": p.issuer, "subject": subject, "sid": sid}
		if sid == "" {
			if err := tx.Exec(`UPDATE users SET sessions_revoked_at = GREATEST(COALESCE(sessions_revoked_at, @at), @at)
				WHERE `+of("id"), args).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`DELETE FROM sessions WHERE created_at < @at AND (@sid = '' OR sid IN (@sid, ''))
			AND `+of("user_id"), args).Error
	})
}

func (p *People) UserID(ctx context.Context, subject string) (string, error) {
	var ids []uuid.UUID
	if err := p.db.WithContext(ctx).Raw("SELECT user_id FROM identities WHERE issuer = ? AND subject = ?", p.issuer, subject).
		Scan(&ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", errNotFound
	}
	return ids[0].String(), nil
}

func (p *People) Subject(ctx context.Context, userID string) (string, error) {
	id, err := uid(userID)
	if err != nil {
		return "", err
	}
	var subjects []string
	if err := p.db.WithContext(ctx).Raw("SELECT subject FROM identities WHERE user_id = ? AND issuer = ?", id, p.issuer).
		Scan(&subjects).Error; err != nil {
		return "", err
	}
	if len(subjects) == 0 {
		return "", errNotFound
	}
	return subjects[0], nil
}

func (p *People) Subjects(ctx context.Context) ([]string, error) {
	var out []string
	err := p.db.WithContext(ctx).Raw("SELECT subject FROM identities WHERE issuer = ? ORDER BY subject", p.issuer).Scan(&out).Error
	return out, err
}

func (p *People) Cursor(ctx context.Context) (client.Cursor, error) {
	var m KipitidCursorModel
	err := p.db.WithContext(ctx).First(&m, "issuer = ?", p.issuer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return client.Cursor{}, nil
	}
	return client.Cursor{Epoch: m.Epoch, Seq: m.Seq}, err
}

func (p *People) SetCursor(ctx context.Context, c client.Cursor) error {
	return synced(ctx, p.db, func(tx *gorm.DB) error {
		return tx.Save(&KipitidCursorModel{Issuer: p.issuer, Epoch: c.Epoch, Seq: c.Seq}).Error
	})
}

// HandOver links i to account i.UserID in place of the person kipitid's sync made for i, who never signed in here, if
// any: their friendships, blocks and tags move onto the account and their profile, kipitid's as last pulled, becomes the
// account's, the hikes from before kept at the account's visibility when it is wider, in this transaction. The
// account then owes kipitid the link, and its profile: kipitid's may have changed since it was pulled, or not be
// pulled yet, and its next one caps again (People.UpsertUser). ErrConflict when the account is linked already or i is
// an account's.
func (a *Accounts) HandOver(ctx context.Context, i accounts.ExternalIdentity) error {
	id, err := uid(i.UserID)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The account first, as UpsertUser: a hike or tag added meanwhile waits for the caps.
		if _, err := lockUser(tx, id); err != nil {
			return err
		}
		var people []UserModel
		if err := tx.Raw(`SELECT * FROM users WHERE email IS NULL AND `+of("id")+` FOR UPDATE`,
			map[string]any{"issuer": i.Issuer, "subject": i.Subject}).Scan(&people).Error; err != nil {
			return err
		}
		if len(people) > 0 {
			if err := keepHikes(tx, "u.id = @id", social.Visibility(people[0].Visibility), map[string]any{"id": id}); err != nil {
				return err
			}
			if err := takeOver(tx, people[0].ID, id); err != nil {
				return err
			}
		}
		if _, err := linkFirst(tx, i); err != nil {
			return err
		}
		return owe(tx, i.UserID)
	})
}

// other is the other side of friendship f from user u's.
const other = "(CASE WHEN %[1]s.requester_id = %[2]s THEN %[1]s.addressee_id ELSE %[1]s.requester_id END)"

// takeOver moves the friendships, blocks and tags of the person from to the account to, and deletes from (and its identity).
// Where both have a friendship with someone, the account's stays unless the person's is accepted: kipitid merges the
// account's in next (Linked), accepted winning, so the copy then matches it.
func takeOver(tx *gorm.DB, from, to uuid.UUID) error {
	args := map[string]any{"from": from, "to": to}
	for _, q := range []string{
		`DELETE FROM friendships a WHERE (a.requester_id = @to OR a.addressee_id = @to) AND EXISTS (
			SELECT 1 FROM friendships f WHERE (f.requester_id = @from OR f.addressee_id = @from) AND f.accepted_at IS NOT NULL
			AND ` + fmt.Sprintf(other, "f", "@from") + ` = ` + fmt.Sprintf(other, "a", "@to") + `)`,
		`UPDATE friendships f SET
			requester_id = CASE WHEN f.requester_id = @from THEN @to ELSE f.requester_id END,
			addressee_id = CASE WHEN f.addressee_id = @from THEN @to ELSE f.addressee_id END
			WHERE (f.requester_id = @from OR f.addressee_id = @from) AND ` + fmt.Sprintf(other, "f", "@from") + ` <> @to
			AND NOT EXISTS (SELECT 1 FROM friendships a WHERE (a.requester_id = @to OR a.addressee_id = @to)
				AND ` + fmt.Sprintf(other, "a", "@to") + ` = ` + fmt.Sprintf(other, "f", "@from") + `)`,
		moveBlocks,
		endBlocked,
		// The person's profile (but a language kipitid has none of) and bans, kipitid's and an admin's here, and their
		// sign-out everywhere are the account's from now on: the profile is kipitid's, edited there.
		`UPDATE users t SET name = f.name, picture = f.picture, visibility = f.visibility, language = COALESCE(NULLIF(f.language, ''), t.language),
			kipitid_banned = f.kipitid_banned,
			sessions_revoked_at = GREATEST(COALESCE(t.sessions_revoked_at, f.sessions_revoked_at), f.sessions_revoked_at),
			banned_at = COALESCE(t.banned_at, f.banned_at),
			ban_reason = CASE WHEN t.banned_at IS NULL THEN f.ban_reason ELSE t.ban_reason END
			FROM users f WHERE t.id = @to AND f.id = @from`,
		`UPDATE hike_participants p SET user_id = @to WHERE p.user_id = @from
			AND NOT EXISTS (SELECT 1 FROM hike_participants q WHERE q.hike_id = p.hike_id AND q.user_id = @to)`,
		`DELETE FROM users WHERE id = @from`,
	} {
		if err := tx.Exec(q, args).Error; err != nil {
			return err
		}
	}
	return nil
}

func (a *Accounts) OwedLinks(ctx context.Context) ([]string, error) {
	var ids []uuid.UUID
	if err := a.db.WithContext(ctx).Raw("SELECT id FROM users WHERE import_owed_at IS NOT NULL AND email IS NOT NULL ORDER BY id").
		Scan(&ids).Error; err != nil {
		return nil, err
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out, nil
}

func (a *Accounts) SettleLink(ctx context.Context, userID string) error {
	id, err := uid(userID)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE users SET import_owed_at = NULL WHERE id = ?", id))
}

// LeaveUser deletes the user's data, as DeleteUser does, but keeps them a person of kipitid's world, not on kipitrek,
// with their identities and the friendships and blocks kipitid holds. ErrConflict for the last admin, as DeleteUser.
func (a *Accounts) LeaveUser(ctx context.Context, userID string) error {
	return a.remove(ctx, userID, true)
}

// leaveTx is LeaveUser in tx, with the user's row locked.
func leaveTx(tx *gorm.DB, id uuid.UUID) error {
	var u UserModel
	if err := tx.First(&u, "id = ?", id).Error; err != nil {
		return mapErr(err)
	}
	var is []identityRow
	if err := tx.Raw("SELECT * FROM identities i WHERE user_id = ? AND "+linked("i"), id).Scan(&is).Error; err != nil {
		return err
	}
	// The friendships kipitid holds: with accounts made here, not linked, they go with the account.
	var fs []FriendshipModel
	if err := tx.Raw(`SELECT f.* FROM friendships f WHERE (f.requester_id = @id OR f.addressee_id = @id)
		AND EXISTS (SELECT 1 FROM identities o WHERE o.user_id = `+fmt.Sprintf(other, "f", "@id")+` AND `+linked("o")+`)`,
		map[string]any{"id": id}).Scan(&fs).Error; err != nil {
		return err
	}
	// So are the blocks, and those made here of them: they would come back unblocked.
	var bs []struct {
		BlockerID, BlockedID uuid.UUID
		CreatedAt            time.Time
	}
	if err := tx.Raw(`SELECT b.* FROM blocks b WHERE b.blocked_id = @id OR (b.blocker_id = @id
		AND EXISTS (SELECT 1 FROM identities o WHERE o.user_id = b.blocked_id AND `+linked("o")+`))`,
		map[string]any{"id": id}).Scan(&bs).Error; err != nil {
		return err
	}
	// Deleting the row takes everything tied to it, tables added later included; the person comes back as new.
	if err := tx.Delete(&UserModel{}, "id = ?", id).Error; err != nil {
		return err
	}
	person := UserModel{ID: u.ID, Name: u.Name, Visibility: u.Visibility, Language: u.Language, Picture: u.Picture, CreatedAt: time.Now()}
	if err := tx.Create(&person).Error; err != nil {
		return err
	}
	for _, i := range is {
		if err := tx.Exec(`INSERT INTO identities (id, user_id, issuer, subject, email, created_at, last_used_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, i.ID, i.UserID, i.Issuer, i.Subject, i.Email, i.CreatedAt, i.LastUsedAt).Error; err != nil {
			return err
		}
	}
	for _, b := range bs {
		if err := tx.Exec("INSERT INTO blocks (blocker_id, blocked_id, created_at) VALUES (?, ?, ?)", b.BlockerID, b.BlockedID, b.CreatedAt).Error; err != nil {
			return err
		}
	}
	if len(fs) == 0 {
		return nil
	}
	return tx.Omit(clause.Associations).Create(&fs).Error
}
