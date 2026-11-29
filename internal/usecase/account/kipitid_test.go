package account

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// fakeKipitid takes the profile changes, and the sync then writes them to users.
type fakeKipitid struct {
	users *fakeUsers
	sent  []Profile
	err   error
}

func (k *fakeKipitid) UpdateProfile(_ context.Context, id uuid.UUID, p Profile) error {
	if k.err != nil {
		return k.err
	}
	k.sent = append(k.sent, p)
	u := k.users.users[id]
	if p.Name != nil {
		u.Name = *p.Name
	}
	if p.Visibility != nil {
		u.Visibility = *p.Visibility
	}
	if p.Language != nil {
		u.Language = *p.Language
	}
	return nil
}

// Connected, the profile of an account kipitid signs in is kipitid's: changes go there, after kipitrek's checks,
// and are read back. An account made here keeps its own.
func TestProfileAtKipitid(t *testing.T) {
	ctx := context.Background()
	ana, local := uuid.New(), uuid.New()
	users := newFake(ana, local)
	users.users[ana].Subject = "sub-ana"
	k := &fakeKipitid{users: users}
	svc := NewService(users)
	svc.ConnectKipitid(k)

	if u, err := svc.UpdateName(ctx, ana, "  Ana  "); err != nil || u.Name != "Ana" {
		t.Errorf("name = %+v, %v", u, err)
	}
	if u, err := svc.UpdateVisibility(ctx, ana, social.VisibilityPublic); err != nil || u.Visibility != social.VisibilityPublic {
		t.Errorf("visibility = %+v, %v", u, err)
	}
	if u, err := svc.UpdateLanguage(ctx, ana, domain.LanguageFrench); err != nil || u.Language != domain.LanguageFrench {
		t.Errorf("language = %+v, %v", u, err)
	}
	if _, err := svc.UpdateName(ctx, ana, strings.Repeat("a", MaxNameLength+1)); err == nil {
		t.Error("a long name went through")
	}
	if _, err := svc.UpdateVisibility(ctx, ana, "nonsense"); err == nil {
		t.Error("a bad visibility went through")
	}
	if _, err := svc.UpdateLanguage(ctx, ana, "de"); err == nil {
		t.Error("a bad language went through")
	}
	if len(k.sent) != 3 {
		t.Errorf("sent %d changes to kipitid", len(k.sent))
	}

	if u, err := svc.UpdateName(ctx, local, "Bo"); err != nil || u.Name != "Bo" || len(k.sent) != 3 {
		t.Errorf("an account made here: %+v, %v", u, err)
	}
	k.err = errors.New("kipitid is down")
	if _, err := svc.UpdateName(ctx, ana, "Ana K"); !errors.Is(err, k.err) || users.users[ana].Name != "Ana" {
		t.Errorf("kipitid down: %v, name %q", err, users.users[ana].Name)
	}
	if _, err := svc.UpdateName(ctx, uuid.New(), "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}
