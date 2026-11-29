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
	ID           uuid.UUID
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
	CreatedAt       time.Time
}

type UserRepository interface {
	Create(ctx context.Context, u *User) error
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetBySubject(ctx context.Context, issuer, subject string) (*User, error)
	// LinkSubject makes an account that signs in here sign in at the provider from now on, and drops its password: it is
	// no use any more. It returns ErrConflict
	// when the account has a subject already, or the subject has an account.
	LinkSubject(ctx context.Context, id uuid.UUID, issuer, subject string) error
	SetAdmin(ctx context.Context, id uuid.UUID, admin bool) error
	MarkEmailVerified(ctx context.Context, id uuid.UUID, at time.Time) error
	// AcceptInvite clears InvitedAt once the invite link was followed.
	AcceptInvite(ctx context.Context, id uuid.UUID) error
	UpdatePassword(ctx context.Context, id uuid.UUID, hash string) error
	// Delete removes the user and, through cascading foreign keys, everything
	// tied to them: hikes, tags, friendships, kudos, comments and sessions.
	Delete(ctx context.Context, id uuid.UUID) error
	// Count returns how many accounts exist.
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
