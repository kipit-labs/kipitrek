package account

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// fakeUsers is the store with what the profile and the leaving need: the rest of the interface panics.
type fakeUsers struct {
	domain.AccountRepository
	users map[string]*domain.User
	// linked are the users with an identity at kipitid; left those who left kipitrek, deleted those deleted.
	linked, left, deleted map[string]bool
}

func newFake(ids ...string) *fakeUsers {
	f := &fakeUsers{users: map[string]*domain.User{}, linked: map[string]bool{}, left: map[string]bool{}, deleted: map[string]bool{}}
	for _, id := range ids {
		u := &domain.User{}
		u.ID, u.Email = id, id+"@b.c"
		f.users[id] = u
	}
	return f
}

func (f *fakeUsers) GetUser(_ context.Context, id string) (domain.User, error) {
	if u, ok := f.users[id]; ok {
		return *u, nil
	}
	return domain.User{}, domain.ErrNotFound
}

func (f *fakeUsers) UpdateProfile(_ context.Context, u domain.User) error {
	if _, ok := f.users[u.ID]; !ok {
		return domain.ErrNotFound
	}
	f.users[u.ID] = &u
	return nil
}

func (f *fakeUsers) ListIdentities(_ context.Context, id string) ([]accounts.ExternalIdentity, error) {
	if f.linked[id] {
		return []accounts.ExternalIdentity{{UserID: id, Subject: "sub-" + id}}, nil
	}
	return nil, nil
}

func (f *fakeUsers) DeleteUser(_ context.Context, id string) error { f.deleted[id] = true; return nil }
func (f *fakeUsers) LeaveUser(_ context.Context, id string) error  { f.left[id] = true; return nil }

func ptr[T any](v T) *T { return &v }

func TestUpdateName(t *testing.T) {
	users := newFake("ana")
	svc := NewService(users, false)
	ctx := context.Background()

	u, err := svc.UpdateMe(ctx, *users.users["ana"], Profile{Name: ptr("  Alain  ")})
	if err != nil || u.Name != "Alain" || users.users["ana"].Name != "Alain" {
		t.Fatalf("name = %q, %v: want trimmed", u.Name, err)
	}
	if u, err = svc.UpdateMe(ctx, u, Profile{Name: ptr("")}); err != nil || u.Name != "" {
		t.Fatalf("clearing name: %v, %q", err, u.Name)
	}
	if _, err := svc.UpdateMe(ctx, u, Profile{Name: ptr(strings.Repeat("é", accounts.MaxName+1))}); !errors.Is(err, accounts.ErrNameTooLong) {
		t.Fatalf("too long: got %v", err)
	}
	if users.users["ana"].Name != "" {
		t.Errorf("a refused name was saved: %q", users.users["ana"].Name)
	}
}

func TestUpdateVisibility(t *testing.T) {
	users := newFake("ana")
	svc := NewService(users, false)
	ctx := context.Background()

	u, err := svc.UpdateMe(ctx, *users.users["ana"], Profile{Visibility: ptr(social.VisibilityFriends)})
	if err != nil || u.Visibility != social.VisibilityFriends || users.users["ana"].Visibility != social.VisibilityFriends {
		t.Fatalf("user = %+v, %v", u, err)
	}
	var ve *domain.ValidationError
	if _, err := svc.UpdateMe(ctx, u, Profile{Visibility: ptr(social.Visibility("everyone"))}); !errors.As(err, &ve) || ve.Field != "visibility" {
		t.Errorf("invalid visibility err = %v", err)
	}
}

func TestUpdateLanguage(t *testing.T) {
	users := newFake("ana")
	svc := NewService(users, false)
	ctx := context.Background()

	u, err := svc.UpdateMe(ctx, *users.users["ana"], Profile{Language: ptr("fr")})
	if err != nil || u.Language != "fr" {
		t.Fatalf("language = %q, %v", u.Language, err)
	}
	var ve *domain.ValidationError
	for _, l := range []string{"de", ""} {
		if _, err := svc.UpdateMe(ctx, u, Profile{Language: ptr(l)}); !errors.As(err, &ve) || ve.Field != "language" {
			t.Errorf("language %q: want a validation error, got %v", l, err)
		}
	}
}

// Connected, the profile of an account kipitid signs in is edited on kipitid's account page and comes only from its
// sync: changing it here is not found, and leaves it as it is. An account made here keeps its own; disconnected,
// every account does.
func TestProfileAtKipitid(t *testing.T) {
	ctx := context.Background()
	users := newFake("ana", "local")
	users.linked["ana"] = true
	users.users["ana"].Name = "Ana"
	svc := NewService(users, true)

	for name, p := range map[string]Profile{
		"name":       {Name: ptr("Ana K")},
		"visibility": {Visibility: ptr(social.VisibilityPublic)},
		"language":   {Language: ptr("fr")},
	} {
		if _, err := svc.UpdateMe(ctx, *users.users["ana"], p); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if u := users.users["ana"]; u.Name != "Ana" || u.Visibility != "" || u.Language != "" {
		t.Errorf("changed here: %+v", u)
	}
	if u, err := svc.UpdateMe(ctx, *users.users["local"], Profile{Name: ptr("Bo")}); err != nil || u.Name != "Bo" {
		t.Errorf("an account made here: %+v, %v", u, err)
	}
	if u, err := NewService(users, false).UpdateMe(ctx, *users.users["ana"], Profile{Name: ptr("Ana K")}); err != nil || u.Name != "Ana K" {
		t.Errorf("disconnected: %+v, %v", u, err)
	}
}

// Connected, deleting an account linked to kipitid leaves kipitrek: the person stays kipitid's. Any other is deleted.
func TestRepoDeleteUser(t *testing.T) {
	ctx := context.Background()
	users := newFake("ana", "local")
	users.linked["ana"] = true
	for _, c := range []struct {
		connected bool
		id        string
		leaves    bool
	}{{true, "ana", true}, {true, "local", false}, {false, "ana", false}} {
		users.left, users.deleted = map[string]bool{}, map[string]bool{}
		if err := (Repo{AccountRepository: users, Connected: c.connected}).DeleteUser(ctx, c.id); err != nil {
			t.Fatal(err)
		}
		if users.left[c.id] != c.leaves || users.deleted[c.id] == c.leaves {
			t.Errorf("connected %v, %s: left %v, deleted %v", c.connected, c.id, users.left, users.deleted)
		}
	}
}
