package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Accounts is the accounts module's storage (accounts.Repo) on kipitrek's tables, kipitrek's own of the accounts
// (domain.UserRepository), and the storage half of kipitid's world (HandOver, OwedLinks, SettleLink).
type Accounts struct {
	db *gorm.DB
	// leaves: connected to kipitid, deleting an account linked to it only takes it off kipitrek (LeaveUser).
	leaves bool
}

func NewAccounts(db *gorm.DB) *Accounts { return &Accounts{db: db} }

// Connected is the store of an app connected to kipitid: DeleteUser leaves kipitrek for an account linked to it,
// deciding in the transaction that reads its identities, so a link landing meanwhile can't be deleted with it.
func (a *Accounts) Connected() *Accounts { return &Accounts{db: a.db, leaves: true} }

var _ domain.AccountRepository = (*Accounts)(nil)

// kind is a failure both shared modules know, each by its own error: the accounts module's rules and the social
// module's (domain's) check it with errors.Is against theirs.
type kind struct {
	msg  string
	same []error
}

func (k *kind) Error() string        { return k.msg }
func (k *kind) Is(target error) bool { return slices.Contains(k.same, target) }

var (
	errNotFound = &kind{"not found", []error{social.ErrNotFound, accounts.ErrNotFound}}
	errConflict = &kind{"conflict", []error{social.ErrConflict, accounts.ErrConflict}}
)

func mapErr(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return errNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return errConflict
	}
	return err
}

// changed is ErrNotFound when the statement matched no row.
// stamp is now as Postgres keeps it, to the microsecond: what a store returns reads back the same.
func stamp() time.Time { return time.Now().Truncate(time.Microsecond) }

func changed(res *gorm.DB) error {
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

// uid is the uuid an id of the module's stands for: ErrNotFound for anything else, which no row has.
func uid(id string) (uuid.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, errNotFound
	}
	return u, nil
}

// parsed is uid for a lookup that finds nothing, rather than fails, on an id no row has.
func parsed(id string) (uuid.UUID, bool) {
	u, err := uuid.Parse(id)
	return u, err == nil
}

// accountRow is a users row as the module reads it, with its groups and whether it has a second factor.
type accountRow struct {
	ID                uuid.UUID  `gorm:"column:id"`
	Email             *string    `gorm:"column:email"`
	EmailVerifiedAt   *time.Time `gorm:"column:email_verified_at"`
	Name              string     `gorm:"column:name"`
	Username          *string    `gorm:"column:username"`
	PasswordHash      string     `gorm:"column:password_hash"`
	Language          string     `gorm:"column:language"`
	BannedAt          *time.Time `gorm:"column:banned_at"`
	BanReason         string     `gorm:"column:ban_reason"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	TOTPSecret        string     `gorm:"column:totp_secret"`
	LinkOwed          bool       `gorm:"column:link_owed"`
	Visibility        string     `gorm:"column:visibility"`
	KipitidVisibility *string    `gorm:"column:kipitid_visibility"`
	VisibilityFrom    string     `gorm:"column:visibility_from"`
	Picture           string     `gorm:"column:picture"`
	AvatarID          string     `gorm:"column:avatar_id"`
	KipitidBanned     bool       `gorm:"column:kipitid_banned"`
	SessionsRevokedAt *time.Time `gorm:"column:sessions_revoked_at"`
	MFA               bool       `gorm:"column:mfa"`
	Groups            string     `gorm:"column:groups"`
	LastSignInAt      *time.Time `gorm:"column:last_sign_in_at"`
}

func (r accountRow) domain() domain.User {
	groups := []string{}
	if r.Groups != "" {
		groups = strings.Split(r.Groups, ",")
	}
	return domain.User{
		Account: accounts.Account{ID: r.ID.String(), Email: deref(r.Email), EmailVerifiedAt: r.EmailVerifiedAt, Name: r.Name,
			Username: deref(r.Username), PasswordHash: r.PasswordHash, Groups: groups, Language: r.Language, BannedAt: r.BannedAt,
			BanReason: r.BanReason, CreatedAt: r.CreatedAt, TOTPSecret: r.TOTPSecret, MFA: r.MFA, LastSignInAt: r.LastSignInAt,
			LinkOwed: r.LinkOwed},
		Visibility:        social.Visibility(r.Visibility),
		KipitidVisibility: social.Visibility(deref(r.KipitidVisibility)),
		VisibilityFrom:    r.VisibilityFrom,
		Picture:           r.Picture,
		AvatarID:          r.AvatarID,
		KipitidBanned:     r.KipitidBanned,
		SessionsRevokedAt: r.SessionsRevokedAt,
	}
}

// selectAccounts reads users u whole, as accountRow.
const selectAccounts = `SELECT u.id, u.email, u.email_verified_at, u.name, u.username, u.password_hash, u.language, u.banned_at,
	u.ban_reason, u.created_at, u.totp_secret, u.import_owed_at IS NOT NULL AS link_owed, u.visibility, u.kipitid_visibility,
	u.visibility_from, u.picture, u.avatar_id, u.kipitid_banned, u.sessions_revoked_at,
	(u.totp_secret <> '' OR EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = u.id)) AS mfa,
	coalesce((SELECT string_agg(g.name, ',' ORDER BY g.name) FROM user_groups g WHERE g.user_id = u.id), '') AS groups`

func (a *Accounts) one(ctx context.Context, where string, args ...any) (domain.User, error) {
	var rows []accountRow
	if err := a.db.WithContext(ctx).Raw(selectAccounts+" FROM users u WHERE "+where, args...).Scan(&rows).Error; err != nil {
		return domain.User{}, mapErr(err)
	}
	if len(rows) == 0 {
		return domain.User{}, errNotFound
	}
	return rows[0].domain(), nil
}

// CountUsers counts the accounts on kipitrek: not the people of kipitid who haven't signed in here.
func (a *Accounts) CountUsers(ctx context.Context) (int, error) {
	var n int64
	err := a.db.WithContext(ctx).Model(&UserModel{}).Where("email IS NOT NULL").Count(&n).Error
	return int(n), err
}

func (a *Accounts) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	var created domain.User
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		created, err = createUser(tx, u)
		return err
	})
	return created, err
}

// createUser inserts u and its groups in tx, the caller's transaction.
func createUser(tx *gorm.DB, u domain.User) (domain.User, error) {
	id := uuid.New()
	if u.ID != "" { // the ID a passkey made for the account
		var err error
		if id, err = uuid.Parse(u.ID); err != nil {
			return domain.User{}, err
		}
	}
	u.ID, u.CreatedAt = id.String(), stamp()
	if u.Visibility == "" {
		u.Visibility = social.VisibilityPrivate
	}
	u.VisibilityFrom = "kipitid"
	if u.Groups == nil {
		u.Groups = []string{}
	}
	if u.Username != "" {
		if err := claimUsername(tx, id, u.Username); err != nil {
			return domain.User{}, err
		}
	}
	var owed *time.Time
	if u.LinkOwed {
		owed = &u.CreatedAt
	}
	err := tx.Exec(`INSERT INTO users (id, email, email_verified_at, name, username, password_hash, visibility, language,
		banned_at, ban_reason, import_owed_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, orNull(u.Email), u.EmailVerifiedAt, u.Name, orNull(u.Username), u.PasswordHash, string(u.Visibility), u.Language,
		u.BannedAt, u.BanReason, owed, u.CreatedAt).Error
	if err != nil {
		return domain.User{}, mapErr(err)
	}
	for _, g := range u.Groups {
		if err := tx.Exec("INSERT INTO user_groups (user_id, name) VALUES (?, ?)", id, g).Error; err != nil {
			return domain.User{}, mapErr(err)
		}
	}
	return u, nil
}

func (a *Accounts) GetUser(ctx context.Context, id string) (domain.User, error) {
	u, err := uid(id)
	if err != nil {
		return domain.User{}, err
	}
	return a.one(ctx, "u.id = ?", u)
}

func (a *Accounts) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return a.one(ctx, "u.email = ?", email)
}

// ListUsers lists the accounts, not the people of kipitid who haven't signed in here; once the app left kipitid, them
// too: they are its own, and get a way in from its admins.
func (a *Accounts) ListUsers(ctx context.Context) ([]domain.User, error) {
	var rows []accountRow
	// The audit log keeps the email, not the account: audit_events_email_kind_at serves the lookup.
	err := a.db.WithContext(ctx).Raw(selectAccounts+`,
		(SELECT max(e.at) FROM audit_events e WHERE e.email = u.email AND e.kind IN ?) AS last_sign_in_at
		FROM users u WHERE u.email IS NOT NULL OR EXISTS (SELECT 1 FROM kipitid_cursors WHERE issuer LIKE ?)
		ORDER BY lower(u.name), u.id`, accounts.SignInKinds, accounts.LeftIssuer("%")).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]domain.User, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

func (a *Accounts) UpdatePassword(ctx context.Context, id, hash string) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, u))
}

func (a *Accounts) SetEmail(ctx context.Context, id, email string, verifiedAt *time.Time) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := changed(tx.Exec("UPDATE users SET email = ?, email_verified_at = ? WHERE id = ?", email, verifiedAt, u)); err != nil {
			return err
		}
		return tx.Exec("DELETE FROM password_resets WHERE user_id = ?", u).Error
	})
}

// UpdateProfile saves the name and language kipitrek's own settings edit.
func (a *Accounts) UpdateProfile(ctx context.Context, u domain.User) error {
	id, err := uid(u.ID)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE users SET name = ?, language = ? WHERE id = ?", u.Name, u.Language, id))
}

func (a *Accounts) ChooseVisibility(ctx context.Context, user string, v *social.Visibility) error {
	id, err := uid(user)
	if err != nil {
		return err
	}
	if v == nil {
		return changed(a.db.WithContext(ctx).Exec(`UPDATE users SET visibility = kipitid_visibility, visibility_from = 'kipitid'
			WHERE id = ? AND kipitid_visibility IS NOT NULL`, id))
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE users SET visibility = ?, visibility_from = 'app' WHERE id = ?", string(*v), id))
}

func (a *Accounts) SetUsername(ctx context.Context, id, name string) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := claimUsername(tx, u, name); err != nil {
			return err
		}
		return changed(tx.Exec("UPDATE users SET username = ? WHERE id = ?", name, u))
	})
}

// claimUsername writes name down as user id's in usernames, for good; ErrUsernameTaken when it is another account's,
// even a deleted one.
func claimUsername(tx *gorm.DB, id uuid.UUID, name string) error {
	res := tx.Exec(`INSERT INTO usernames (name, user_id, claimed_at) VALUES (?, ?, now())
		ON CONFLICT (name) DO UPDATE SET claimed_at = excluded.claimed_at WHERE usernames.user_id = excluded.user_id`, name, id)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return accounts.ErrUsernameTaken
	}
	return nil
}

// lockAdmins locks the admin group's rows until tx ends and returns its members: a write that must leave an admin
// runs after any other one under way, and sees what it left. READ COMMITTED alone would let two such writes each see
// the other admin and both go.
func lockAdmins(tx *gorm.DB) ([]adminRow, error) {
	var rows []adminRow
	err := tx.Raw("SELECT user_id, by_provider FROM user_groups WHERE name = ? ORDER BY user_id FOR UPDATE", accounts.GroupAdmin).
		Scan(&rows).Error
	return rows, err
}

// adminRow is an admin, and whether the home provider's groups hold it (by_provider) rather than the app.
type adminRow struct {
	UserID     uuid.UUID
	ByProvider bool
}

// lastAdmin is whether taking u out of admins leaves none it must: an own admin needs another own one, a provider's
// admin any other.
func lastAdmin(admins []adminRow, u uuid.UUID) bool {
	var target *adminRow
	own, others := 0, 0
	for i, a := range admins {
		switch {
		case a.UserID == u:
			target = &admins[i]
		case !a.ByProvider:
			own++
			others++
		default:
			others++
		}
	}
	switch {
	case target == nil:
		return false
	case target.ByProvider:
		return others == 0
	}
	return own == 0
}

// lockUser locks user id's row until tx ends: its ban and its groups change one at a time. ErrNotFound without it.
func lockUser(tx *gorm.DB, id uuid.UUID) (bannedAt *time.Time, err error) {
	var rows []struct{ BannedAt *time.Time }
	if err := tx.Raw("SELECT banned_at FROM users WHERE id = ? FOR UPDATE", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errNotFound
	}
	return rows[0].BannedAt, nil
}

// SetGroup adds user id to group or takes them out. ErrConflict when that would make a banned account a member, or
// leave no admin.
func (a *Accounts) SetGroup(ctx context.Context, id, group string, member bool) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	// The user's row, then the admins': the order DeleteUser takes them in too, so neither waits on the other.
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		banned, err := lockUser(tx, u)
		if err != nil {
			return err
		}
		if !member && group == accounts.GroupAdmin {
			admins, err := lockAdmins(tx)
			if err != nil {
				return err
			}
			if lastAdmin(admins, u) {
				return errConflict
			}
		}
		if !member {
			return tx.Exec("DELETE FROM user_groups WHERE user_id = ? AND name = ?", u, group).Error
		}
		if banned != nil {
			return errConflict
		}
		// Made admin here, a provider's admin holds the group of its own from then on.
		return tx.Exec(`INSERT INTO user_groups (user_id, name) VALUES (?, ?)
			ON CONFLICT (user_id, name) DO UPDATE SET by_provider = false`, u, group).Error
	})
}

// SetBan bans user id at at with reason, or lifts the ban for a nil at. ErrConflict to ban an admin.
func (a *Accounts) SetBan(ctx context.Context, id string, at *time.Time, reason string) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockUser(tx, u); err != nil {
			return err
		}
		if at != nil {
			var admin int64
			if err := tx.Raw("SELECT count(*) FROM user_groups WHERE user_id = ? AND name = ?", u, accounts.GroupAdmin).
				Scan(&admin).Error; err != nil {
				return err
			}
			if admin > 0 {
				return errConflict
			}
		}
		return tx.Exec("UPDATE users SET banned_at = ?, ban_reason = ? WHERE id = ?", at, reason, u).Error
	})
}

// DeleteUser removes the account and, through cascading foreign keys, everything of it: groups, sessions, identities,
// second factors, invites it made, reset links, hikes, tags, friendships, kudos and comments. Connected, an account
// linked to kipitid leaves instead (LeaveUser). ErrConflict for the last admin (lastAdmin).
func (a *Accounts) DeleteUser(ctx context.Context, id string) error {
	return a.remove(ctx, id, false)
}

// remove deletes user id, or makes them leave kipitrek when leave is set or the store leaves and they are linked; in
// one transaction, after the user's row and the admins' are locked (SetGroup's order).
func (a *Accounts) remove(ctx context.Context, id string, leave bool) error {
	u, err := uid(id)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockUser(tx, u); err != nil {
			return err
		}
		admins, err := lockAdmins(tx)
		if err != nil {
			return err
		}
		if lastAdmin(admins, u) {
			return errConflict
		}
		if !leave && a.leaves {
			var at int64
			if err := tx.Raw("SELECT count(*) FROM identities i WHERE user_id = ? AND "+linked("i"), u).Scan(&at).Error; err != nil {
				return err
			}
			leave = at > 0
		}
		if leave {
			return leaveTx(tx, u)
		}
		return changed(tx.Exec("DELETE FROM users WHERE id = ?", u))
	})
}
