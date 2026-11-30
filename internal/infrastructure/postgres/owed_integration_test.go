//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The link step owes kipitid the account's friendships, in the link itself, and with no person to take over, its
// profile is still its own until kipitid's comes (Settled leaves that to the sync).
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
	if got, _ := users.GetByID(ctx, u.ID); !got.ImportOwed || !got.ProfileOwed {
		t.Errorf("linked: %+v", got)
	}
	if err := users.Settled(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); got.ImportOwed || !got.ProfileOwed {
		t.Errorf("settled: %+v", got)
	}
}

// hikeVisibility is the hike's own visibility, "" when it follows its owner's.
func hikeVisibility(t *testing.T, p *People, id string) social.Visibility {
	t.Helper()
	var m HikeModel
	if err := p.db.Select("visibility").First(&m, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return social.Visibility(deref(m.Visibility))
}

// The first profile kipitid's sync brings for an account that owed it its own (signed in before the first sync, or
// linked before kipitid had the person) keeps the hikes that followed the account's visibility at it when kipitid's
// is wider, and leaves them following it when it is the same or narrower. Later profiles freeze nothing, and a
// language kipitid has none of stays.
func TestPeopleFirstProfileKeepsHikes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	account := func(v social.Visibility) *domain.User {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", Visibility: v,
			Language: domain.LanguageFrench, Issuer: issuer, Subject: uuid.NewString(), CreatedAt: time.Now()}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	ana, bo := account(social.VisibilityPrivate), account(social.VisibilityFriends)
	if err := p.OweProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.SetCursor(ctx, client.Cursor{Epoch: "e", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	cy := account(social.VisibilityPrivate) // after the first sync: owes nothing
	if err := p.OweProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	followed, own, boHike, cyHike := newHike(t, p.db, ana.ID.String()), newHike(t, p.db, ana.ID.String()),
		newHike(t, p.db, bo.ID.String()), newHike(t, p.db, cy.ID.String())
	p.db.Model(&HikeModel{}).Where("id = ?", own).Update("visibility", "public")

	upsert := func(u *domain.User, v social.Visibility) {
		t.Helper()
		if err := p.UpsertUser(ctx, client.User{Subject: u.Subject, Name: "at kipitid", Visibility: v}); err != nil {
			t.Fatal(err)
		}
	}
	upsert(ana, social.VisibilityFriends)
	upsert(bo, social.VisibilityPrivate)
	upsert(cy, social.VisibilityPublic)
	for id, want := range map[string]social.Visibility{followed: social.VisibilityPrivate, own: social.VisibilityPublic, boHike: "", cyHike: ""} {
		if got := hikeVisibility(t, p, id); got != want {
			t.Errorf("hike %s: %q, want %q", id, got, want)
		}
	}
	if got, _ := users.GetByID(ctx, ana.ID); got.Visibility != social.VisibilityFriends || got.Name != "at kipitid" ||
		got.Language != domain.LanguageFrench || got.ProfileOwed {
		t.Errorf("Ana: %+v", got)
	}

	// Owed no more: a wider visibility later freezes nothing, the hikes from then on follow it.
	later := newHike(t, p.db, ana.ID.String())
	upsert(ana, social.VisibilityPublic)
	if got := hikeVisibility(t, p, later); got != "" {
		t.Errorf("a hike after the first profile: %q", got)
	}
}

// Linking takes over the person kipitid's sync made, with their profile: when theirs is wider, the account's hikes
// that followed its own keep it; when it is the same or narrower, they follow it. All or nothing with the link.
func TestUserLinkKeepsHikes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	link := func(local, kipitid social.Visibility) (string, error) {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "h", Visibility: local, CreatedAt: time.Now()}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", u.ID) })
		h := newHike(t, p.db, u.ID.String())
		person := p.person(t, "Person")
		p.db.Model(&UserModel{}).Where("id = ?", person.ID).Update("visibility", string(kipitid))
		return h, users.LinkSubject(ctx, u.ID, issuer, person.Subject, true)
	}
	for _, c := range []struct{ local, kipitid, want social.Visibility }{
		{social.VisibilityPrivate, social.VisibilityFriends, social.VisibilityPrivate},
		{social.VisibilityFriends, social.VisibilityPublic, social.VisibilityFriends},
		{social.VisibilityFriends, social.VisibilityFriends, ""},
		{social.VisibilityPublic, social.VisibilityPrivate, ""},
	} {
		h, err := link(c.local, c.kipitid)
		if err != nil {
			t.Fatal(err)
		}
		if got := hikeVisibility(t, p, h); got != c.want {
			t.Errorf("%s here, %s at kipitid: %q, want %q", c.local, c.kipitid, got, c.want)
		}
	}

	// A link that fails changes no hike.
	taken := p.person(t, "Taken")
	if err := users.Join(ctx, taken.ID, uuid.NewString()+"@test.local", time.Now()); err != nil {
		t.Fatal(err)
	}
	u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "h", Issuer: issuer,
		Subject: uuid.NewString(), CreatedAt: time.Now()}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	h := newHike(t, p.db, u.ID.String())
	if err := users.LinkSubject(ctx, u.ID, issuer, uuid.NewString(), true); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("linking an account linked already: %v", err)
	}
	if got := hikeVisibility(t, p, h); got != "" {
		t.Errorf("after a failed link: %q", got)
	}
}
