//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

// owesProfile reports whether the account's profile is still its own until kipitid's comes (profile_owed_at).
func owesProfile(t *testing.T, db *gorm.DB, id uuid.UUID) bool {
	t.Helper()
	var m UserModel
	if err := db.Select("profile_owed_at").First(&m, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return m.ProfileOwedAt != nil
}

// The link step owes kipitid the account's friendships, in the link itself, and its profile is still its own until
// kipitid's comes (Settled leaves that to the sync).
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
	if got, _ := users.GetByID(ctx, u.ID); !got.ImportOwed || !owesProfile(t, p.db, u.ID) {
		t.Errorf("linked: %+v", got)
	}
	if err := users.Settled(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); got.ImportOwed || !owesProfile(t, p.db, u.ID) {
		t.Errorf("settled: %+v", got)
	}
}

// hikeVisibility is the hike's cap through its owner, "" for none.
func hikeVisibility(t *testing.T, p *People, id string) social.Visibility {
	t.Helper()
	var m HikeModel
	if err := p.db.Select("visibility").First(&m, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return social.Visibility(deref(m.Visibility))
}

// tagVisibility is the hike's cap through someone tagged on it, "" for none.
func tagVisibility(t *testing.T, p *People, hike string, user uuid.UUID) social.Visibility {
	t.Helper()
	var m HikeParticipantModel
	if err := p.db.Select("visibility").First(&m, "hike_id = ? AND user_id = ?", hike, user).Error; err != nil {
		t.Fatal(err)
	}
	return social.Visibility(deref(m.Visibility))
}

// tag tags user on hike.
func tag(t *testing.T, db *gorm.DB, hike string, user uuid.UUID) {
	t.Helper()
	if err := NewHikeRepository(db).AddParticipant(context.Background(), uuid.MustParse(hike), user, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// The first profile kipitid's sync brings for an account that owed it its own (signed in before the first sync, or
// linked) caps its hikes from before, and its part in those it was tagged on before, at the account's visibility when
// kipitid's is wider, a cap they had already only narrowing; when kipitid's is the same or narrower, nothing is
// capped. Later profiles cap nothing, and a language kipitid has none of stays.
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
	followed, capped, boHike := newHike(t, p.db, ana.ID.String()), newHike(t, p.db, ana.ID.String()), newHike(t, p.db, bo.ID.String())
	p.db.Model(&HikeModel{}).Where("id = ?", capped).Update("visibility", "public")
	tag(t, p.db, boHike, ana.ID)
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
	afterMark, cyHike := newHike(t, p.db, ana.ID.String()), newHike(t, p.db, cy.ID.String())
	tag(t, p.db, boHike, cy.ID)

	upsert := func(u *domain.User, v social.Visibility) {
		t.Helper()
		if err := p.UpsertUser(ctx, client.User{Subject: u.Subject, Name: "at kipitid", Visibility: v}); err != nil {
			t.Fatal(err)
		}
	}
	upsert(ana, social.VisibilityFriends)
	upsert(bo, social.VisibilityPrivate)
	upsert(cy, social.VisibilityPublic)
	for id, want := range map[string]social.Visibility{followed: social.VisibilityPrivate, capped: social.VisibilityPrivate, afterMark: "", boHike: "", cyHike: ""} {
		if got := hikeVisibility(t, p, id); got != want {
			t.Errorf("hike %s: %q, want %q", id, got, want)
		}
	}
	if got := tagVisibility(t, p, boHike, ana.ID); got != social.VisibilityPrivate {
		t.Errorf("Ana's tag on Bo's hike: %q", got)
	}
	if got := tagVisibility(t, p, boHike, cy.ID); got != "" {
		t.Errorf("Cy's tag on Bo's hike: %q", got)
	}
	if got, _ := users.GetByID(ctx, ana.ID); got.Visibility != social.VisibilityFriends || got.Name != "at kipitid" ||
		got.Language != domain.LanguageFrench || owesProfile(t, p.db, ana.ID) {
		t.Errorf("Ana: %+v", got)
	}

	// Owed no more: a wider visibility later freezes nothing, the hikes from then on follow it.
	later := newHike(t, p.db, ana.ID.String())
	upsert(ana, social.VisibilityPublic)
	if got := hikeVisibility(t, p, later); got != "" {
		t.Errorf("a hike after the first profile: %q", got)
	}
}

// Linking takes over the person kipitid's sync made, with their profile: when theirs is wider, the account's hikes,
// and its part in those it is tagged on, are capped at its own; when it is the same or narrower, nothing is. The
// person may be stale: the next profile kipitid's sync brings caps again. All or nothing with the link.
func TestUserLinkKeepsHikes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	other := newHike(t, p.db, p.person(t, "Other").ID.String())
	type linked struct {
		id      uuid.UUID
		subject string
		hike    string
	}
	link := func(local, kipitid social.Visibility) (linked, error) {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "h", Visibility: local, CreatedAt: time.Now()}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", u.ID) })
		h := newHike(t, p.db, u.ID.String())
		tag(t, p.db, other, u.ID)
		person := p.person(t, "Person")
		p.db.Model(&UserModel{}).Where("id = ?", person.ID).Update("visibility", string(kipitid))
		return linked{u.ID, person.Subject, h}, users.LinkSubject(ctx, u.ID, issuer, person.Subject, true)
	}
	for _, c := range []struct{ local, kipitid, want social.Visibility }{
		{social.VisibilityPrivate, social.VisibilityFriends, social.VisibilityPrivate},
		{social.VisibilityFriends, social.VisibilityPublic, social.VisibilityFriends},
		{social.VisibilityFriends, social.VisibilityFriends, ""},
		{social.VisibilityPublic, social.VisibilityPrivate, ""},
	} {
		l, err := link(c.local, c.kipitid)
		if err != nil {
			t.Fatal(err)
		}
		if got, tagged := hikeVisibility(t, p, l.hike), tagVisibility(t, p, other, l.id); got != c.want || tagged != c.want {
			t.Errorf("%s here, %s at kipitid: %q, tagged %q, want %q", c.local, c.kipitid, got, tagged, c.want)
		}
	}

	// Kipitid's person was the same as the account when pulled, but is public by now: its next profile caps what came
	// before the link, not the hikes and tags since, which showed as kipitid's already.
	l, err := link(social.VisibilityFriends, social.VisibilityFriends)
	if err != nil {
		t.Fatal(err)
	}
	since, otherSince := newHike(t, p.db, l.id.String()), newHike(t, p.db, p.person(t, "Other").ID.String())
	tag(t, p.db, otherSince, l.id)
	if err := p.UpsertUser(ctx, client.User{Subject: l.subject, Name: "Person", Visibility: social.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if got, tagged := hikeVisibility(t, p, l.hike), tagVisibility(t, p, other, l.id); got != social.VisibilityFriends || tagged != social.VisibilityFriends {
		t.Errorf("stale person: %q, tagged %q", got, tagged)
	}
	if got, tagged := hikeVisibility(t, p, since), tagVisibility(t, p, otherSince, l.id); got != "" || tagged != "" {
		t.Errorf("since the link: %q, tagged %q", got, tagged)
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

// The lists through someone show only the hikes whose cap through them is one of those asked for, and each person
// tagged shows as far as the hike shows through them.
func TestHikeCaps(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	hikes := NewHikeRepository(p.db)
	ana, bo := p.person(t, "Ana"), p.person(t, "Bo") // showing to their friends
	own, tagged := newHike(t, p.db, ana.ID.String()), newHike(t, p.db, bo.ID.String())
	tag(t, p.db, tagged, ana.ID)
	p.db.Model(&HikeModel{}).Where("id = ?", own).Update("visibility", "public")
	p.db.Model(&HikeParticipantModel{}).Where("hike_id = ?", tagged).Update("visibility", "private")

	for _, c := range []struct {
		shown []social.Visibility
		want  int
	}{{social.VisibleTo(social.RelationNone), 1}, {social.VisibleTo(social.RelationSelf), 2}} {
		list, err := hikes.ListByUser(ctx, ana.ID, c.shown)
		if err != nil || len(list) != c.want {
			t.Errorf("hikes through Ana shown %v: %d, %v", c.shown, len(list), err)
		}
		tracks, err := hikes.ListTracks(ctx, ana.ID, c.shown, 0)
		if err != nil || len(tracks) != c.want {
			t.Errorf("tracks through Ana shown %v: %d, %v", c.shown, len(tracks), err)
		}
	}
	ps, err := hikes.ListParticipants(ctx, uuid.MustParse(tagged))
	if err != nil || len(ps) != 1 || ps[0].Visibility != social.VisibilityPrivate {
		t.Errorf("tagged = %+v, %v", ps, err)
	}
	h, err := hikes.Find(ctx, uuid.MustParse(own))
	if err != nil || h.Visibility != social.VisibilityPublic || h.Owner.Visibility != social.VisibilityFriends {
		t.Errorf("own = %+v, %v", h, err)
	}
}
