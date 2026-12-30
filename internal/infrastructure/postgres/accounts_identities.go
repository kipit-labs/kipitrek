package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The accounts module's identities: people at the sign-in provider (kipitid), linked to accounts. kipitrek has one
// provider and no table of them: any issuer is taken.

type identityRow struct {
	ID         uuid.UUID  `gorm:"column:id"`
	UserID     uuid.UUID  `gorm:"column:user_id"`
	Issuer     string     `gorm:"column:issuer"`
	Subject    string     `gorm:"column:subject"`
	Email      string     `gorm:"column:email"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	LastUsedAt *time.Time `gorm:"column:last_used_at"`
}

func (r identityRow) domain() accounts.ExternalIdentity {
	return accounts.ExternalIdentity{ID: r.ID.String(), UserID: r.UserID.String(), Issuer: r.Issuer, Subject: r.Subject,
		Email: r.Email, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

func newIdentityRow(i accounts.ExternalIdentity) (identityRow, error) {
	user, err := uid(i.UserID)
	return identityRow{ID: uuid.New(), UserID: user, Issuer: i.Issuer, Subject: i.Subject, Email: i.Email, CreatedAt: stamp()}, err
}

func insertIdentity(tx *gorm.DB, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	r, err := newIdentityRow(i)
	if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	err = tx.Exec(`INSERT INTO identities (id, user_id, issuer, subject, email, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		r.ID, r.UserID, r.Issuer, r.Subject, r.Email, r.CreatedAt).Error
	return r.domain(), mapErr(err)
}

// linkFirst is insertIdentity refusing an account with an identity at i's issuer. tx is a transaction: the account
// stays locked until it ends, so two links can't both see none.
func linkFirst(tx *gorm.DB, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	r, err := newIdentityRow(i)
	if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	if _, err := lockUser(tx, r.UserID); err != nil {
		return accounts.ExternalIdentity{}, err
	}
	res := tx.Exec(`INSERT INTO identities (id, user_id, issuer, subject, email, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM identities WHERE user_id = ? AND issuer = ?)`,
		r.ID, r.UserID, r.Issuer, r.Subject, r.Email, r.CreatedAt, r.UserID, r.Issuer)
	if err := changed(res); errors.Is(err, errNotFound) {
		return accounts.ExternalIdentity{}, errConflict
	} else if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	return r.domain(), nil
}

func (a *Accounts) LinkIdentity(ctx context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	return insertIdentity(a.db.WithContext(ctx), i)
}

func (a *Accounts) LinkFirstIdentity(ctx context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	var linked accounts.ExternalIdentity
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		linked, err = linkFirst(tx, i)
		return err
	})
	return linked, err
}

// LinkOwedIdentity is LinkFirstIdentity marking the account owing kipitid the link (owe).
func (a *Accounts) LinkOwedIdentity(ctx context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	var linked accounts.ExternalIdentity
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		if linked, err = linkFirst(tx, i); err != nil {
			return err
		}
		return owe(tx, linked.UserID, nil)
	})
	return linked, err
}

// owe marks account id owing kipitid its link, and awaiting its first sync, which shows its hikes to no one new
// (People.UpsertUser). shown is what the person whose place it took showed at kipitid, nil for none (SettleLink).
func owe(tx *gorm.DB, id string, shown *string) error {
	user, err := uid(id)
	if err != nil {
		return err
	}
	return changed(tx.Exec("UPDATE users SET import_owed_at = now(), kipitid_visibility = NULL, link_visibility = ? WHERE id = ?", shown, user))
}

func (a *Accounts) identities(ctx context.Context, query string, args ...any) ([]accounts.ExternalIdentity, error) {
	var rows []identityRow
	if err := a.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]accounts.ExternalIdentity, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

func (a *Accounts) GetIdentity(ctx context.Context, issuer, subject string) (accounts.ExternalIdentity, error) {
	is, err := a.identities(ctx, "SELECT * FROM identities WHERE issuer = ? AND subject = ?", issuer, subject)
	if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	if len(is) == 0 {
		return accounts.ExternalIdentity{}, errNotFound
	}
	return is[0], nil
}

func (a *Accounts) ListIdentities(ctx context.Context, userID string) ([]accounts.ExternalIdentity, error) {
	user, ok := parsed(userID)
	if !ok {
		return []accounts.ExternalIdentity{}, nil
	}
	return a.identities(ctx, "SELECT * FROM identities WHERE user_id = ? ORDER BY created_at, id", user)
}

func (a *Accounts) IdentityUsed(ctx context.Context, id, email string, at time.Time) error {
	i, err := uid(id)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE identities SET email = ?, last_used_at = ? WHERE id = ?", email, at, i))
}

// signsIn holds when the account of identities row i has another way in: a password, a passkey, or an identity at
// another issuer the app hasn't left.
var signsIn = `(EXISTS (SELECT 1 FROM users w WHERE w.id = i.user_id AND w.password_hash <> '')
	OR EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id = i.user_id)
	OR EXISTS (SELECT 1 FROM identities j WHERE j.user_id = i.user_id AND j.issuer <> i.issuer AND ` + linked("j") + `))`

// UnlinkIdentity refuses, in the statement itself, to take the account's last way to sign in.
func (a *Accounts) UnlinkIdentity(ctx context.Context, userID, id string) (accounts.ExternalIdentity, error) {
	user, err := uid(userID)
	if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	i, err := uid(id)
	if err != nil {
		return accounts.ExternalIdentity{}, err
	}
	// What kipitid said of the account goes with it: linked again, its next sync is a first one.
	is, err := a.identities(ctx, `WITH gone AS (DELETE FROM identities i WHERE i.id = ? AND i.user_id = ? AND `+signsIn+` RETURNING i.*),
		forgotten AS (UPDATE users SET kipitid_visibility = NULL, link_visibility = NULL, picture = '', avatar_id = '' WHERE id IN (SELECT user_id FROM gone))
		SELECT * FROM gone`, i, user)
	if err != nil || len(is) > 0 {
		return firstOr(is), err
	}
	have, err := a.identities(ctx, "SELECT * FROM identities WHERE id = ? AND user_id = ?", i, user)
	if err == nil && len(have) > 0 {
		return accounts.ExternalIdentity{}, errConflict
	}
	return accounts.ExternalIdentity{}, errNotFound
}

func firstOr(is []accounts.ExternalIdentity) accounts.ExternalIdentity {
	if len(is) == 0 {
		return accounts.ExternalIdentity{}
	}
	return is[0]
}

func (a *Accounts) CreateExternalUser(ctx context.Context, u domain.User, i accounts.ExternalIdentity) (domain.User, error) {
	var created domain.User
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		u.PasswordHash, u.Groups = "", nil
		if created, err = createUser(tx, u); err != nil {
			return err
		}
		i.UserID = created.ID
		if _, err = insertIdentity(tx, i); err != nil {
			return err
		}
		// Made ahead of the sync that brings them, they have no visibility of their own to keep: it follows kipitid's.
		return tx.Exec(`UPDATE users SET kipitid_visibility = visibility WHERE id = ?
			AND EXISTS (SELECT 1 FROM kipitid_cursors WHERE issuer = ?)`, created.ID, i.Issuer).Error
	})
	return created, err
}

// JoinUser gives a person kipitid's sync made, with no email, theirs; ErrConflict once they have one, or when the
// email is another account's.
func (a *Accounts) JoinUser(ctx context.Context, id, email string) error {
	user, err := uid(id)
	if err != nil {
		return err
	}
	res := a.db.WithContext(ctx).Exec("UPDATE users SET email = ?, created_at = now() WHERE id = ? AND email IS NULL", email, user)
	if err := changed(res); !errors.Is(err, errNotFound) {
		return err
	}
	if _, err := a.GetUser(ctx, id); err != nil {
		return err
	}
	return errConflict
}

// SetProviderAdmin writes the admin group as the home provider says, with no last-admin condition (by_provider).
func (a *Accounts) SetProviderAdmin(ctx context.Context, id string, admin bool) error {
	user, err := uid(id)
	if err != nil {
		return err
	}
	if _, err := a.GetUser(ctx, id); err != nil {
		return err
	}
	// The provider gives and takes back only its own: an admin made here keeps the group either way.
	q := "DELETE FROM user_groups WHERE user_id = ? AND name = ? AND by_provider"
	if admin {
		q = "INSERT INTO user_groups (user_id, name, by_provider) VALUES (?, ?, true) ON CONFLICT DO NOTHING"
	}
	return mapErr(a.db.WithContext(ctx).Exec(q, user, accounts.GroupAdmin).Error)
}
