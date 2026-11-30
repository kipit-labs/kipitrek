package account

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Connected, the profile of an account kipitid signs in is edited on kipitid's account page and comes only from its
// sync: changing it here is not found, and leaves it as it is. An account made here keeps its own.
func TestProfileAtKipitid(t *testing.T) {
	ctx := context.Background()
	ana, local := uuid.New(), uuid.New()
	users := newFake(ana, local)
	users.users[ana].Subject = "sub-ana"
	users.users[ana].Name = "Ana"
	svc := NewService(users)
	svc.ConnectKipitid()

	if _, err := svc.UpdateName(ctx, ana, "Ana K"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("name: %v", err)
	}
	if _, err := svc.UpdateVisibility(ctx, ana, social.VisibilityPublic); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("visibility: %v", err)
	}
	if _, err := svc.UpdateLanguage(ctx, ana, domain.LanguageFrench); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("language: %v", err)
	}
	if u := users.users[ana]; u.Name != "Ana" || u.Visibility != "" || u.Language != "" {
		t.Errorf("changed here: %+v", u)
	}

	if u, err := svc.UpdateName(ctx, local, "Bo"); err != nil || u.Name != "Bo" {
		t.Errorf("an account made here: %+v, %v", u, err)
	}
	if _, err := svc.UpdateName(ctx, uuid.New(), "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}
