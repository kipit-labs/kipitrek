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
	// KipitidVisibility is what they set at kipitid, "" until its first sync after the account is linked.
	KipitidVisibility social.Visibility `json:"kipitidVisibility,omitempty"`
	// VisibilityFrom is whose choice Visibility is: "kipitid", followed; "link", kept when the account was linked, which
	// kipitid's can only make stricter; "app", picked here, whatever kipitid says.
	VisibilityFrom string `json:"visibilityFrom"`
	// Picture is the version of their picture at kipitid, which keeps it, "" without one (social.Person.Picture).
	Picture string `json:"picture,omitempty"`
	// AvatarID is their id at kipitid, which their generated avatar is drawn from in every app, "" for an account kipitid's
	// sync doesn't know: never another provider's subject, which can be an email.
	AvatarID string `json:"avatarId,omitempty"`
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
	// UpdateProfile saves u's name and language.
	UpdateProfile(ctx context.Context, u User) error
	// ChooseVisibility makes v the user's choice here, nil to follow kipitid's: ErrNotFound while its first sync is
	// awaited, or without kipitid.
	ChooseVisibility(ctx context.Context, userID string, v *social.Visibility) error
	// ListIdentities are the user's identities at the sign-in provider.
	ListIdentities(ctx context.Context, userID string) ([]accounts.ExternalIdentity, error)
}

// AccountRepository is the store whole: the accounts module's Repo and kipitrek's own of the accounts.
type AccountRepository interface {
	accounts.Repo[User]
	UserRepository
}
