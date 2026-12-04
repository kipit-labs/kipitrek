// Package account holds what kipitrek adds to the accounts module's accounts: its own profile field (visibility),
// and what an account of kipitid's world does on leaving.
package account

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Service edits the signed-in user's profile. Connected to kipitid, a linked account's profile (name, language,
// visibility) is kipitid's: edited on its account page, for every app, and written here only by its sync.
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
	Name       *string            `json:"name"`
	Language   *string            `json:"language"`
	Visibility *social.Visibility `json:"visibility"`
}

// UpdateMe changes me's profile: ErrNotFound when it is kipitid's, as if there were none here to change.
func (s *Service) UpdateMe(ctx context.Context, me domain.User, p Profile) (domain.User, error) {
	if err := p.apply(&me); err != nil {
		return domain.User{}, err
	}
	if s.connected {
		ids, err := s.users.ListIdentities(ctx, me.ID)
		if err != nil {
			return domain.User{}, err
		}
		if len(ids) > 0 {
			return domain.User{}, domain.ErrNotFound
		}
	}
	return me, s.users.UpdateProfile(ctx, me)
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
	if p.Visibility != nil {
		if !p.Visibility.Valid() {
			return &domain.ValidationError{Field: "visibility", Message: "must be private, friends or public", Code: "invalid_visibility"}
		}
		me.Visibility = *p.Visibility
	}
	return nil
}

// Repo is the store as the accounts module's repository. Connected to kipitid, deleting an account linked to it
// leaves kipitrek instead: the person stays, as kipitid's, with their friendships, not on kipitrek anymore.
type Repo struct {
	domain.AccountRepository
	Connected bool
}

func (r Repo) DeleteUser(ctx context.Context, id string) error {
	if r.Connected {
		ids, err := r.ListIdentities(ctx, id)
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			return r.LeaveUser(ctx, id)
		}
	}
	return r.AccountRepository.DeleteUser(ctx, id)
}
