package domain

import (
	"context"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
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

// User is an account (the accounts module's part: sign-in, groups, bans, second factors) with kipitrek's own fields.
// It goes to its owner and to admins whole: private fields are `json:"-"`.
type User struct {
	accounts.Account
	// Visibility is who sees the user's profile and hikes.
	Visibility social.Visibility `json:"visibility"`
	// KipitidBanned is set while kipitid bans the person, and SessionsRevokedAt is their last sign-out everywhere
	// there: no sign-in from before it starts a session. Both come from kipitid's sync.
	KipitidBanned     bool       `json:"-"`
	SessionsRevokedAt *time.Time `json:"-"`
}

// Joined reports whether the user is on kipitrek: false for a person of kipitid's world who never signed in here,
// or who left (connected to kipitid, the people of its world all have a user here).
func (u *User) Joined() bool { return u.Email != "" }

// UserRepository keeps what is kipitrek's own of the accounts; the rest is the accounts module's Repo.
type UserRepository interface {
	// UpdateProfile saves u's name, language and visibility.
	UpdateProfile(ctx context.Context, u User) error
	// ListIdentities are the user's identities at the sign-in provider.
	ListIdentities(ctx context.Context, userID string) ([]accounts.ExternalIdentity, error)
	// LeaveUser deletes the user's data, as deleting the account does, but keeps them a person of kipitid's world (not
	// Joined), with their identity and friendships: those are kipitid's.
	LeaveUser(ctx context.Context, id string) error
}

// AccountRepository is the store whole: the accounts module's Repo and kipitrek's own of the accounts.
type AccountRepository interface {
	accounts.Repo[User]
	UserRepository
}
