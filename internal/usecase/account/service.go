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
	// kipitid is set when connected: the profiles of the accounts it signs in are its own.
	kipitid bool
}

func NewService(users domain.AccountRepository) *Service {
	return &Service{users: users}
}

// ConnectKipitid leaves the profiles of the accounts kipitid signs in to kipitid: they are edited on its account
// page, for every app, and come only from its sync.
func (s *Service) ConnectKipitid() { s.kipitid = true }

// ownProfile is ErrNotFound when the user's profile is kipitid's, not the app's to change.
func (s *Service) ownProfile(ctx context.Context, userID uuid.UUID) error {
	if !s.kipitid {
		return nil
	}
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.Subject != "" {
		return domain.ErrNotFound
	}
	return nil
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
	if err := s.ownProfile(ctx, userID); err != nil {
		return nil, err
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
	if err := s.ownProfile(ctx, userID); err != nil {
		return nil, err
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
	if err := s.ownProfile(ctx, userID); err != nil {
		return nil, err
	}
	if err := s.users.UpdateLanguage(ctx, userID, l); err != nil {
		return nil, err
	}
	return s.users.GetByID(ctx, userID)
}
