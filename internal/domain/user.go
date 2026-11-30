package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
)

// Language is a UI language the app is translated to. Empty means the user
// never picked one.
type Language string

const (
	LanguageEnglish Language = "en"
	LanguageFrench  Language = "fr"
)

// Languages lists every supported language, English first as the fallback.
var Languages = []Language{LanguageEnglish, LanguageFrench}

func (l Language) Valid() bool {
	switch l {
	case LanguageEnglish, LanguageFrench:
		return true
	}
	return false
}

type User struct {
	ID uuid.UUID
	// Email is "" for a person of kipitid's world who hasn't signed in here yet (Joined).
	Email        string
	Name         string
	PasswordHash string
	// Visibility is who sees the user's profile and hikes.
	Visibility social.Visibility
	// Language is what the user reads the app and its emails in.
	Language Language
	// EmailVerifiedAt is nil until the user follows the link sent to Email.
	EmailVerifiedAt *time.Time
	// IsAdmin grants access to the admin panel. The first account is an admin.
	IsAdmin bool
	// BannedAt is set while an admin bars the user from signing in, for
	// BanReason, which the user sees when they try.
	BannedAt  *time.Time
	BanReason string
	// InvitedAt is set while an account an admin created waits for its owner
	// to follow the invite link.
	InvitedAt *time.Time
	// Issuer and Subject are who the user is at the OpenID Connect provider (kipitid) they sign in with, a subject
	// unique at its issuer; both "" for an account that signs in here. Such an account signs in only there.
	Issuer, Subject string
	// KipitidBanned is set while kipitid bans the person, and SessionsRevokedAt is their last sign-out everywhere
	// there: no sign-in from before it starts a session.
	KipitidBanned     bool
	SessionsRevokedAt *time.Time
	// ImportOwed is set while kipitid has yet to take the friendships of an account the link step linked: no session
	// starts until it has (Linked). ProfileOwed is set while the account's profile is still its own from before
	// kipitid's: the first one kipitid's sync brings keeps the hikes that followed it from showing to more people
	// (People.UpsertUser).
	ImportOwed, ProfileOwed bool
	CreatedAt               time.Time
}

// Joined reports whether the user is on kipitrek: false for a person of kipitid's world who never signed in here,
// or who left (connected to kipitid, the people of its world all have a user here).
func (u *User) Joined() bool { return u.Email != "" }

type UserRepository interface {
	Create(ctx context.Context, u *User) error
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetBySubject(ctx context.Context, issuer, subject string) (*User, error)
	// LinkSubject makes an account that signs in here sign in at the provider from now on, and drops its password: it is
	// no use any more. It returns ErrConflict
	// when the account has a subject already, or the subject has an account. A person of kipitid's world with the
	// subject who isn't on kipitrek (not Joined) is merged into the account instead: their friendships and tags move
	// to it, theirs winning where accepted, their profile (kipitid's), bans and sign-out everywhere too, and their user
	// goes. owes sets
	// ImportOwed in the same write, and either freezes the hikes that followed the account's visibility at it when
	// the person's (kipitid's) is wider, or, with no person to take over, sets ProfileOwed.
	LinkSubject(ctx context.Context, id uuid.UUID, issuer, subject string, owes bool) error
	// Settled clears ImportOwed once kipitid took the account's friendships.
	Settled(ctx context.Context, id uuid.UUID) error
	// ListOwed returns the accounts that owe kipitid something.
	ListOwed(ctx context.Context) ([]User, error)
	// Join gives a person of kipitid's world their email at their first sign-in here, at: they are on kipitrek from
	// then on. ErrEmailTaken when another account has it, ErrConflict when they joined already.
	Join(ctx context.Context, id uuid.UUID, email string, at time.Time) error
	// Leave deletes the user's data, as Delete does, but keeps them a person of kipitid's world (not Joined, from at),
	// with their friendships: those are kipitid's.
	Leave(ctx context.Context, id uuid.UUID, at time.Time) error
	SetAdmin(ctx context.Context, id uuid.UUID, admin bool) error
	MarkEmailVerified(ctx context.Context, id uuid.UUID, at time.Time) error
	// AcceptInvite clears InvitedAt once the invite link was followed.
	AcceptInvite(ctx context.Context, id uuid.UUID) error
	UpdatePassword(ctx context.Context, id uuid.UUID, hash string) error
	// Delete removes the user and, through cascading foreign keys, everything
	// tied to them: hikes, tags, friendships, kudos, comments and sessions.
	Delete(ctx context.Context, id uuid.UUID) error
	// Count returns how many accounts exist: the people on kipitrek (Joined).
	Count(ctx context.Context) (int64, error)
	// CountLocalAdmins returns how many accounts made here are admins: the provider's come and go with its groups.
	CountLocalAdmins(ctx context.Context) (int64, error)
}

// AdminUser is a user as listed in the admin panel.
type AdminUser struct {
	User
	// Hikes counts the hikes they own.
	Hikes int64
	// LastSeenAt is when they last used any live session.
	LastSeenAt *time.Time
}

// AdminRepository manages accounts on behalf of admins.
type AdminRepository interface {
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	// ListUsers returns a page of users matching query (in email or name, all
	// when empty), oldest first, and how many match in total.
	ListUsers(ctx context.Context, query string, limit, offset int) ([]AdminUser, int64, error)
	GetAdminUser(ctx context.Context, id uuid.UUID) (*AdminUser, error)
	SetAdmin(ctx context.Context, id uuid.UUID, admin bool) error
	// SetBan bans the user when at is set, and lifts the ban when it is nil.
	SetBan(ctx context.Context, id uuid.UUID, at *time.Time, reason string) error
	// SetEmailVerified marks the email verified at at, or unverified when nil.
	SetEmailVerified(ctx context.Context, id uuid.UUID, at *time.Time) error
	// DeletePending deletes a user whose invite is pending and who owns no
	// hikes. It returns ErrConflict when the user no longer qualifies.
	DeletePending(ctx context.Context, id uuid.UUID) error
}

// AccountRepository manages the editable parts of a user's profile.
type AccountRepository interface {
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	UpdateName(ctx context.Context, id uuid.UUID, name string) error
	UpdateVisibility(ctx context.Context, id uuid.UUID, v social.Visibility) error
	UpdateLanguage(ctx context.Context, id uuid.UUID, l Language) error
}
