// Package account holds what kipitrek adds to the accounts module's accounts: its own profile field (visibility),
// and what an account of kipitid's world does on leaving.
package account

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Service edits the signed-in user's profile. Connected to kipitid, a linked account's name and language are
// kipitid's: edited on its account page, for every app, and written here only by its sync. Its visibility follows
// kipitid's until one is picked here.
type Service struct {
	users     domain.AccountRepository
	connected bool
}

func NewService(users domain.AccountRepository, connected bool) *Service {
	return &Service{users: users, connected: connected}
}

// Get returns a user; callers decide who may see them.
func (s *Service) Get(ctx context.Context, id string) (domain.User, error) {
	return s.users.GetUser(ctx, id)
}

// Profile is a change to the signed-in user's profile; nil fields stay.
type Profile struct {
	Name       *string    `json:"name"`
	Language   *string    `json:"language"`
	Visibility Visibility `json:"visibility"`
}

// Visibility is the one picked here, or null for the same as kipitid; Set when the change has either.
type Visibility struct {
	Set  bool
	Pick *social.Visibility
}

func (v *Visibility) UnmarshalJSON(b []byte) error {
	v.Set = true
	return json.Unmarshal(b, &v.Pick)
}

// UpdateMe changes me's profile: ErrNotFound for what is kipitid's, as if there were none here to change.
func (s *Service) UpdateMe(ctx context.Context, me domain.User, p Profile) (domain.User, error) {
	if err := p.apply(&me); err != nil {
		return domain.User{}, err
	}
	if s.connected && (p.Name != nil || p.Language != nil) {
		ids, err := s.users.ListIdentities(ctx, me.ID)
		if err != nil {
			return domain.User{}, err
		}
		// One kept from a kipitid the app left links no one.
		if slices.ContainsFunc(ids, func(i accounts.ExternalIdentity) bool { return !accounts.IsLeftIssuer(i.Issuer) }) {
			return domain.User{}, domain.ErrNotFound
		}
	}
	if p.Visibility.Set {
		if err := s.users.ChooseVisibility(ctx, me.ID, p.Visibility.Pick); err != nil {
			return domain.User{}, err
		}
	}
	if p.Name != nil || p.Language != nil {
		if err := s.users.UpdateProfile(ctx, me); err != nil {
			return domain.User{}, err
		}
	}
	return s.users.GetUser(ctx, me.ID)
}

func (p Profile) apply(me *domain.User) error {
	if p.Name != nil {
		me.Name = strings.TrimSpace(*p.Name)
		if utf8.RuneCountInString(me.Name) > accounts.MaxName {
			return accounts.ErrNameTooLong
		}
	}
	if p.Language != nil {
		if !domain.Language(*p.Language).Valid() {
			return &domain.ValidationError{Field: "language", Message: "unsupported language", Code: "invalid_language"}
		}
		me.Language = *p.Language
	}
	if v := p.Visibility.Pick; v != nil && !v.Valid() {
		return &domain.ValidationError{Field: "visibility", Message: "must be private, friends or public", Code: "invalid_visibility"}
	}
	return nil
}
