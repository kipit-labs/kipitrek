package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// People is the copy of kipitid's people (client.People): a user for every person of its world, by issuer and
// subject, with no email until they sign in here. Its friendships go through FriendshipRepository.
type People struct {
	db     *gorm.DB
	issuer string
}

func NewPeople(db *gorm.DB, issuer string) *People { return &People{db: db, issuer: issuer} }

// UpsertUser makes or updates the user of u.Subject; a visibility kipitrek doesn't know is private, and a language
// it doesn't know (or none) leaves the user's as it was, none for a new one. The first profile of an account that owed kipitid its
// own (ProfileOwedAt) keeps the hikes that followed it at the account's visibility when kipitid's is wider.
func (p *People) UpsertUser(ctx context.Context, u client.User) error {
	lang := domain.Language(u.Language)
	if !lang.Valid() {
		lang = ""
	}
	vis := u.Visibility
	if !vis.Valid() {
		vis = social.VisibilityPrivate
	}
	m := UserModel{ID: uuid.New(), Name: u.Name, Visibility: string(vis), Language: string(lang), Issuer: &p.issuer,
		Subject: &u.Subject, KipitidBanned: u.Banned, CreatedAt: time.Now()}
	return p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Locked first: a link, or a hike or tag added meanwhile, waits for the caps (foreign keys lock it too).
		if err := tx.Exec("SELECT 1 FROM users WHERE issuer = ? AND subject = ? FOR UPDATE", p.issuer, u.Subject).Error; err != nil {
			return err
		}
		if err := keepHikes(tx, "u.issuer = @issuer AND u.subject = @subject AND u.profile_owed_at IS NOT NULL", vis,
			map[string]any{"issuer": p.issuer, "subject": u.Subject}); err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "issuer"}, {Name: "subject"}},
			DoUpdates: clause.Set{
				{Column: clause.Column{Name: "name"}, Value: gorm.Expr("excluded.name")},
				{Column: clause.Column{Name: "visibility"}, Value: gorm.Expr("excluded.visibility")},
				{Column: clause.Column{Name: "language"}, Value: gorm.Expr("COALESCE(NULLIF(excluded.language, ''), users.language)")},
				{Column: clause.Column{Name: "kipitid_banned"}, Value: gorm.Expr("excluded.kipitid_banned")},
				{Column: clause.Column{Name: "profile_owed_at"}, Value: gorm.Expr("NULL")},
			},
		}).Create(&m).Error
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
		WHERE issuer = ? AND email IS NOT NULL AND NOT EXISTS (SELECT 1 FROM kipitid_cursors WHERE issuer = ?)`,
		time.Now(), p.issuer, p.issuer).Error
}

// DeleteUser deletes the user and, through cascading foreign keys, their data, as deleting an account does.
func (p *People) DeleteUser(ctx context.Context, subject string) error {
	return p.db.WithContext(ctx).Delete(&UserModel{}, "issuer = ? AND subject = ?", p.issuer, subject).Error
}

// RevokeSessions ends the sessions made before before, or from a sign-in at kipitid before it (one held in the link
// step). With a sid, only those signed in from that kipitid session, and those that recorded none (from before sids
// were kept, or local ones). With "", all of them, and before is kept for the sign-ins to come
// (domain.User.SessionsRevokedAt): a sid's isn't, or it would refuse the person's other kipitid sessions.
func (p *People) RevokeSessions(ctx context.Context, subject, sid string, before time.Time) error {
	return p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		args := map[string]any{"at": before, "issuer": p.issuer, "subject": subject, "sid": sid}
		if sid == "" {
			if err := tx.Exec(`UPDATE users SET sessions_revoked_at = GREATEST(COALESCE(sessions_revoked_at, @at), @at)
				WHERE issuer = @issuer AND subject = @subject`, args).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`DELETE FROM sessions WHERE (created_at < @at OR auth_at < @at) AND (@sid = '' OR sid IN (@sid, ''))
			AND user_id IN (SELECT id FROM users WHERE issuer = @issuer AND subject = @subject)`, args).Error
	})
}

func (p *People) UserID(ctx context.Context, subject string) (string, error) {
	var m UserModel
	if err := p.db.WithContext(ctx).Select("id").First(&m, "issuer = ? AND subject = ?", p.issuer, subject).Error; err != nil {
		return "", mapErr(err)
	}
	return m.ID.String(), nil
}

func (p *People) Subject(ctx context.Context, userID string) (string, error) {
	ids, err := parseIDs(userID)
	if err != nil {
		return "", err
	}
	var m UserModel
	if err := p.db.WithContext(ctx).Select("subject").First(&m, "id = ? AND issuer = ?", ids[0], p.issuer).Error; err != nil {
		return "", mapErr(err)
	}
	return deref(m.Subject), nil
}

func (p *People) Subjects(ctx context.Context) ([]string, error) {
	var out []string
	err := p.db.WithContext(ctx).Model(&UserModel{}).Where("issuer = ?", p.issuer).Order("subject").Pluck("subject", &out).Error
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
	return p.db.WithContext(ctx).Save(&KipitidCursorModel{Issuer: p.issuer, Epoch: c.Epoch, Seq: c.Seq}).Error
}

func (r *UserRepository) Join(ctx context.Context, id uuid.UUID, email string, at time.Time) error {
	res := r.db.WithContext(ctx).Model(&UserModel{}).Where("id = ? AND email IS NULL", id).
		Updates(map[string]any{"email": email, "created_at": at})
	if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
		return domain.ErrEmailTaken
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		if _, err := r.GetByID(ctx, id); err != nil {
			return err
		}
		return domain.ErrConflict
	}
	return nil
}

// LinkSubject only links an account without a subject, in the write itself, so two links racing can't both win.
func (r *UserRepository) LinkSubject(ctx context.Context, id uuid.UUID, issuer, subject string, owes bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The account first, as UpsertUser: a hike or tag added meanwhile waits for the caps.
		if err := tx.Exec("SELECT 1 FROM users WHERE id = ? FOR UPDATE", id).Error; err != nil {
			return err
		}
		var person UserModel
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "visibility").
			First(&person, "issuer = ? AND subject = ? AND email IS NULL", issuer, subject).Error
		set := map[string]any{"issuer": issuer, "subject": subject, "password_hash": ""}
		switch {
		case err == nil:
			// The person's profile, kipitid's as last pulled, replaces the account's.
			if err := keepHikes(tx, "u.id = @id", social.Visibility(person.Visibility), map[string]any{"id": id}); err != nil {
				return err
			}
			if err := takeOver(tx, person.ID, id); err != nil {
				return err
			}
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		if owes {
			// kipitid's profile may have changed since it was pulled, or not be pulled yet: its next one caps again.
			set["import_owed_at"], set["profile_owed_at"] = time.Now(), time.Now()
		}
		res := tx.Model(&UserModel{}).Where("id = ? AND subject IS NULL", id).Updates(set)
		if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
			return domain.ErrConflict
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			if err := tx.Select("id").First(&UserModel{}, "id = ?", id).Error; err != nil {
				return mapErr(err)
			}
			return domain.ErrConflict
		}
		return nil
	})
}

// other is the other side of friendship f from user u's.
const other = "(CASE WHEN %[1]s.requester_id = %[2]s THEN %[1]s.addressee_id ELSE %[1]s.requester_id END)"

// takeOver moves the friendships and tags of the person from to the account to, and deletes from. Where both have a
// friendship with someone, the account's stays unless the person's is accepted: kipitid merges the account's in
// next (Linked), accepted winning, so the copy then matches it.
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
		// The person's profile (but a language kipitid has none of) and bans, kipitid's and an admin's here, and their
		// sign-out everywhere are the account's from now on: the profile is kipitid's, edited there.
		`UPDATE users t SET name = f.name, visibility = f.visibility, language = COALESCE(NULLIF(f.language, ''), t.language),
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

func (r *UserRepository) Settled(ctx context.Context, id uuid.UUID) error {
	return r.update(ctx, id, map[string]any{"import_owed_at": nil})
}

func (r *UserRepository) ListOwed(ctx context.Context) ([]domain.User, error) {
	var ms []UserModel
	if err := r.db.WithContext(ctx).Find(&ms, "import_owed_at IS NOT NULL").Error; err != nil {
		return nil, err
	}
	out := make([]domain.User, len(ms))
	for i, m := range ms {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *UserRepository) Leave(ctx context.Context, id uuid.UUID, at time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u UserModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, "id = ?", id).Error; err != nil {
			return mapErr(err)
		}
		// The friendships kipitid holds: with accounts made here, not linked, they go with the account.
		var fs []FriendshipModel
		if err := tx.Raw(`SELECT f.* FROM friendships f JOIN users o ON o.id = `+fmt.Sprintf(other, "f", "@id")+`
			WHERE (f.requester_id = @id OR f.addressee_id = @id) AND o.subject IS NOT NULL`,
			map[string]any{"id": id}).Scan(&fs).Error; err != nil {
			return err
		}
		// Deleting the row takes everything tied to it, tables added later included; the person comes back as new.
		if err := tx.Delete(&UserModel{}, "id = ?", id).Error; err != nil {
			return err
		}
		person := UserModel{ID: u.ID, Name: u.Name, Visibility: u.Visibility, Language: u.Language, Issuer: u.Issuer,
			Subject: u.Subject, CreatedAt: at}
		if err := tx.Create(&person).Error; err != nil {
			return err
		}
		if len(fs) == 0 {
			return nil
		}
		return tx.Omit(clause.Associations).Create(&fs).Error
	})
}
