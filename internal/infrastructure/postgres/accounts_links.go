package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The links the module hands out: invites, password resets and sign-ups waiting for their email.

type inviteRow struct {
	ID        uuid.UUID  `gorm:"column:id"`
	TokenHash string     `gorm:"column:token_hash"`
	Email     string     `gorm:"column:email"`
	CreatedBy uuid.UUID  `gorm:"column:created_by"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	UsedAt    *time.Time `gorm:"column:used_at"`
	Emailed   bool       `gorm:"column:emailed"`
}

func (r inviteRow) domain() accounts.Invite {
	return accounts.Invite{ID: r.ID.String(), TokenHash: r.TokenHash, Email: r.Email, CreatedBy: r.CreatedBy.String(),
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt, Emailed: r.Emailed}
}

func (a *Accounts) CreateInvite(ctx context.Context, i accounts.Invite) (accounts.Invite, error) {
	by, err := uid(i.CreatedBy)
	if err != nil {
		return accounts.Invite{}, err
	}
	r := inviteRow{ID: uuid.New(), TokenHash: i.TokenHash, Email: i.Email, CreatedBy: by, CreatedAt: stamp(), ExpiresAt: i.ExpiresAt}
	err = a.db.WithContext(ctx).Exec(`INSERT INTO invites (id, token_hash, email, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, r.ID, r.TokenHash, r.Email, r.CreatedBy, r.CreatedAt, r.ExpiresAt).Error
	return r.domain(), mapErr(err)
}

func (a *Accounts) ListInvites(ctx context.Context) ([]accounts.Invite, error) {
	var rows []inviteRow
	err := a.db.WithContext(ctx).Raw(`SELECT * FROM invites WHERE used_at IS NULL AND expires_at > now()
		ORDER BY created_at DESC, id DESC`).Scan(&rows).Error
	out := make([]accounts.Invite, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, err
}

// liveInvite holds for an invites row i that can still be accepted. Its maker is still an admin, unbanned: an invite
// is an admin's word.
const liveInvite = `i.used_at IS NULL AND i.expires_at > now() AND EXISTS (SELECT 1 FROM users c
	JOIN user_groups g ON g.user_id = c.id AND g.name = 'admin' WHERE c.id = i.created_by AND c.banned_at IS NULL)`

func (a *Accounts) GetInvite(ctx context.Context, tokenHash string) (accounts.Invite, error) {
	var rows []inviteRow
	if err := a.db.WithContext(ctx).Raw("SELECT i.* FROM invites i WHERE i.token_hash = ? AND "+liveInvite, tokenHash).
		Scan(&rows).Error; err != nil {
		return accounts.Invite{}, err
	}
	if len(rows) == 0 {
		return accounts.Invite{}, errNotFound
	}
	return rows[0].domain(), nil
}

func (a *Accounts) OpenInvite(ctx context.Context, id string) (bool, error) {
	i, err := uid(id)
	if err != nil {
		return false, nil
	}
	res := a.db.WithContext(ctx).Exec("UPDATE invites SET opened_at = now() WHERE id = ? AND opened_at IS NULL", i)
	return res.RowsAffected > 0, res.Error
}

func (a *Accounts) AcceptInvite(ctx context.Context, tokenHash string, u domain.User) (domain.User, error) {
	return a.acceptInvite(ctx, tokenHash, u, nil)
}

// AcceptExternalInvite is AcceptInvite, ext linked to the account in the same transaction.
func (a *Accounts) AcceptExternalInvite(ctx context.Context, tokenHash string, u domain.User, ext accounts.ExternalIdentity) (domain.User, error) {
	return a.acceptInvite(ctx, tokenHash, u, &ext)
}

func (a *Accounts) acceptInvite(ctx context.Context, tokenHash string, u domain.User, ext *accounts.ExternalIdentity) (domain.User, error) {
	var created domain.User
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []inviteRow
		if err := tx.Raw("UPDATE invites i SET used_at = now() WHERE i.token_hash = ? AND "+liveInvite+" RETURNING i.*", tokenHash).
			Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return errNotFound
		}
		u.Email, u.Groups = rows[0].Email, nil
		if rows[0].Emailed {
			at := stamp()
			u.EmailVerifiedAt = &at
		}
		var err error
		if created, err = createUser(tx, u); err != nil || ext == nil {
			return err
		}
		ext.UserID = created.ID
		_, err = insertIdentity(tx, *ext)
		return err
	})
	return created, err
}

func (a *Accounts) MarkInviteEmailed(ctx context.Context, id string) error {
	i, err := uid(id)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE invites SET emailed = true WHERE id = ?", i))
}

func (a *Accounts) DeleteInvite(ctx context.Context, id string) (accounts.Invite, error) {
	i, err := uid(id)
	if err != nil {
		return accounts.Invite{}, err
	}
	var rows []inviteRow
	if err := a.db.WithContext(ctx).Raw("DELETE FROM invites WHERE id = ? RETURNING *", i).Scan(&rows).Error; err != nil {
		return accounts.Invite{}, err
	}
	if len(rows) == 0 {
		return accounts.Invite{}, errNotFound
	}
	return rows[0].domain(), nil
}

type resetRow struct {
	TokenHash string    `gorm:"column:token_hash"`
	UserID    uuid.UUID `gorm:"column:user_id"`
	CreatedAt time.Time `gorm:"column:created_at"`
	ExpiresAt time.Time `gorm:"column:expires_at"`
	Recovery  bool      `gorm:"column:recovery"`
}

func (r resetRow) domain() accounts.PasswordReset {
	return accounts.PasswordReset{TokenHash: r.TokenHash, UserID: r.UserID.String(), CreatedAt: r.CreatedAt,
		ExpiresAt: r.ExpiresAt, Recovery: r.Recovery}
}

func (a *Accounts) resets(ctx context.Context, query string, args ...any) (accounts.PasswordReset, error) {
	var rows []resetRow
	if err := a.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return accounts.PasswordReset{}, err
	}
	if len(rows) == 0 {
		return accounts.PasswordReset{}, errNotFound
	}
	return rows[0].domain(), nil
}

func (a *Accounts) ReplaceReset(ctx context.Context, r accounts.PasswordReset) error {
	user, err := uid(r.UserID)
	if err != nil {
		return err
	}
	return mapErr(a.db.WithContext(ctx).Exec(`INSERT INTO password_resets (user_id, token_hash, created_at, expires_at, recovery)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash,
		created_at = excluded.created_at, expires_at = excluded.expires_at, recovery = excluded.recovery`,
		user, r.TokenHash, r.CreatedAt, r.ExpiresAt, r.Recovery).Error)
}

func (a *Accounts) GetReset(ctx context.Context, userID string) (accounts.PasswordReset, error) {
	user, err := uid(userID)
	if err != nil {
		return accounts.PasswordReset{}, err
	}
	return a.resets(ctx, "SELECT * FROM password_resets WHERE user_id = ?", user)
}

func (a *Accounts) FindReset(ctx context.Context, tokenHash string) (accounts.PasswordReset, error) {
	return a.resets(ctx, "SELECT * FROM password_resets WHERE token_hash = ? AND expires_at > now()", tokenHash)
}

// ConsumeReset is one statement: two uses of a link can't both find it.
func (a *Accounts) ConsumeReset(ctx context.Context, tokenHash string) (accounts.PasswordReset, error) {
	return a.resets(ctx, "DELETE FROM password_resets WHERE token_hash = ? AND expires_at > now() RETURNING *", tokenHash)
}

func (a *Accounts) DeleteResets(ctx context.Context, userID string) error {
	user, err := uid(userID)
	if err != nil {
		return nil
	}
	return a.db.WithContext(ctx).Exec("DELETE FROM password_resets WHERE user_id = ?", user).Error
}

type signUpRow struct {
	TokenHash    string    `gorm:"column:token_hash"`
	Email        string    `gorm:"column:email"`
	Name         string    `gorm:"column:name"`
	Username     string    `gorm:"column:username"`
	PasswordHash string    `gorm:"column:password_hash"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	ExpiresAt    time.Time `gorm:"column:expires_at"`
}

func (a *Accounts) ReplaceSignUp(ctx context.Context, s accounts.SignUp) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM signups WHERE email = ? OR expires_at <= now()", s.Email).Error; err != nil {
			return err
		}
		return mapErr(tx.Exec(`INSERT INTO signups (token_hash, email, name, username, password_hash, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, s.TokenHash, s.Email, s.Name, s.Username, s.PasswordHash, s.CreatedAt, s.ExpiresAt).Error)
	})
}

// ConsumeSignUp is one statement: two clicks on the link can't both find it.
func (a *Accounts) ConsumeSignUp(ctx context.Context, tokenHash string) (accounts.SignUp, error) {
	var rows []signUpRow
	if err := a.db.WithContext(ctx).Raw("DELETE FROM signups WHERE token_hash = ? AND expires_at > now() RETURNING *", tokenHash).
		Scan(&rows).Error; err != nil {
		return accounts.SignUp{}, err
	}
	if len(rows) == 0 {
		return accounts.SignUp{}, errNotFound
	}
	r := rows[0]
	return accounts.SignUp{TokenHash: r.TokenHash, Email: r.Email, Name: r.Name, Username: r.Username, PasswordHash: r.PasswordHash,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}, nil
}
