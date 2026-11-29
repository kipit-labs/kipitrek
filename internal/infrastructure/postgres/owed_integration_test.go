//go:build integration

package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// An account linked before the first sync owes kipitid its profile: until it is pushed, kipitid's sync keeps the
// account's name and language, and never widens its visibility.
func TestPeopleOwedProfile(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	linked := func(name string, vis social.Visibility) *domain.User {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", Name: name, Visibility: vis,
			Language: domain.LanguageFrench, Issuer: issuer, Subject: uuid.NewString(), CreatedAt: time.Now()}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	ana, bo := linked("Ana", social.VisibilityPrivate), linked("Bo", social.VisibilityPublic)
	person := p.person(t, "Cy")
	local := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", CreatedAt: time.Now()}
	if err := users.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", local.ID) })

	if err := p.OweProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	owed, err := users.ListOwed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for _, u := range owed {
		if u.Issuer == issuer {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) != 2 || !slices.Contains(ids, ana.ID) || !slices.Contains(ids, bo.ID) {
		t.Errorf("owed: %v, want Ana and Bo only", ids)
	}

	for _, u := range []*domain.User{ana, bo} {
		if err := p.UpsertUser(ctx, client.User{Subject: u.Subject, Name: u.Name + " at kipitid", Language: "en",
			Visibility: social.VisibilityFriends}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := users.GetByID(ctx, ana.ID); got.Name != "Ana" || got.Language != domain.LanguageFrench ||
		got.Visibility != social.VisibilityPrivate || !got.ProfileOwed {
		t.Errorf("Ana, owed: %+v", got)
	}
	if got, _ := users.GetByID(ctx, bo.ID); got.Name != "Bo" || got.Visibility != social.VisibilityFriends {
		t.Errorf("Bo, owed, narrowed at kipitid: %+v", got)
	}
	if err := users.Settled(ctx, ana.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, client.User{Subject: ana.Subject, Name: "Ana at kipitid", Visibility: social.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, ana.ID); got.Name != "Ana at kipitid" || got.Visibility != social.VisibilityPublic || got.ProfileOwed {
		t.Errorf("Ana, settled: %+v", got)
	}

	// After the first sync, nothing more is owed.
	if err := users.Settled(ctx, bo.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.SetCursor(ctx, client.Cursor{Epoch: "e", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := p.OweProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{ana.ID, bo.ID, person.ID} {
		if got, _ := users.GetByID(ctx, id); got.ProfileOwed {
			t.Errorf("owed after the first sync: %+v", got)
		}
	}
}

// The link step owes kipitid the account's profile and friendships, in the link itself.
func TestUserLinkOwes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "h", CreatedAt: time.Now()}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", u.ID) })
	if err := users.LinkSubject(ctx, u.ID, issuer, uuid.NewString(), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); !got.ProfileOwed || !got.ImportOwed {
		t.Errorf("linked: %+v", got)
	}
	if err := users.Settled(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); got.ProfileOwed || got.ImportOwed {
		t.Errorf("settled: %+v", got)
	}
}
