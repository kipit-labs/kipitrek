package account

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

const MaxNameLength = 100

type Service struct {
	users domain.AccountRepository
	// profiles is kipitid, when connected.
	profiles Profiles
}

// Profiles is kipitid, which owns the name, language and visibility of the accounts it signs in: a change goes there
// and comes back through the sync before UpdateProfile returns.
type Profiles interface {
	UpdateProfile(ctx context.Context, userID uuid.UUID, p Profile) error
}

// Profile is a change of the profile at kipitid; nil fields stay.
type Profile struct {
	Name       *string
	Language   *domain.Language
	Visibility *social.Visibility
}

func NewService(users domain.AccountRepository) *Service {
	return &Service{users: users}
}

// ConnectKipitid sends the profile changes of the accounts kipitid signs in to profiles.
func (s *Service) ConnectKipitid(profiles Profiles) { s.profiles = profiles }

// atKipitid sends p to kipitid when it signs the user in, and reads the user back; false when the change is the
// app's own to make.
func (s *Service) atKipitid(ctx context.Context, userID uuid.UUID, p Profile) (bool, *domain.User, error) {
	if s.profiles == nil {
		return false, nil, nil
	}
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return true, nil, err
	}
	if u.Subject == "" {
		return false, nil, nil
	}
	if err := s.profiles.UpdateProfile(ctx, userID, p); err != nil {
		return true, nil, err
	}
	u, err = s.users.GetByID(ctx, userID)
	return true, u, err
}

// Get returns a user; callers decide who may see them.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return s.users.GetByID(ctx, id)
}

// UpdateName sets the display name; an empty name clears it.
func (s *Service) UpdateName(ctx context.Context, userID uuid.UUID, name string) (*domain.User, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxNameLength {
		return nil, &domain.ValidationError{Field: "name", Message: fmt.Sprintf("must be at most %d characters", MaxNameLength), Code: "too_long", Params: map[string]any{"max": MaxNameLength}}
	}
	if at, u, err := s.atKipitid(ctx, userID, Profile{Name: &name}); at {
		return u, err
	}
	if err := s.users.UpdateName(ctx, userID, name); err != nil {
		return nil, err
	}
	return s.users.GetByID(ctx, userID)
}

// UpdateVisibility sets who can see the user's profile and hikes.
func (s *Service) UpdateVisibility(ctx context.Context, userID uuid.UUID, v social.Visibility) (*domain.User, error) {
	if !v.Valid() {
		return nil, &domain.ValidationError{Field: "visibility", Message: "must be private, friends or public", Code: "invalid_visibility"}
	}
	if at, u, err := s.atKipitid(ctx, userID, Profile{Visibility: &v}); at {
		return u, err
	}
	if err := s.users.UpdateVisibility(ctx, userID, v); err != nil {
		return nil, err
	}
	return s.users.GetByID(ctx, userID)
}

// UpdateLanguage sets the language the user reads the app and its emails in.
func (s *Service) UpdateLanguage(ctx context.Context, userID uuid.UUID, l domain.Language) (*domain.User, error) {
	if !l.Valid() {
		return nil, &domain.ValidationError{Field: "language", Message: "unsupported language", Code: "invalid_language"}
	}
	if at, u, err := s.atKipitid(ctx, userID, Profile{Language: &l}); at {
		return u, err
	}
	if err := s.users.UpdateLanguage(ctx, userID, l); err != nil {
		return nil, err
	}
	return s.users.GetByID(ctx, userID)
}
