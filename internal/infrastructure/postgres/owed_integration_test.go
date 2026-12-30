//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The link step owes kipitid the account's friendships, in the link itself, whether or not kipitid has a person for
// it here, and awaits its first sync, whatever kipitid said of it before.
func TestUserLinkOwes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewAccounts(p.db)
	for name, link := range map[string]func(accounts.ExternalIdentity) error{
		"hand over": func(i accounts.ExternalIdentity) error { return users.HandOver(ctx, i) },
		"owed link": func(i accounts.ExternalIdentity) error { _, err := users.LinkOwedIdentity(ctx, i); return err },
	} {
		u := newAccount(t, p.db, domain.User{Account: accounts.Account{PasswordHash: "h"}})
		if err := p.db.Exec("UPDATE users SET kipitid_visibility = 'public' WHERE id = ?", u.ID).Error; err != nil {
			t.Fatal(err)
		}
		if err := link(accounts.ExternalIdentity{UserID: u.ID, Issuer: issuer, Subject: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
		if got, _ := users.GetUser(ctx, u.ID); !got.LinkOwed || got.KipitidVisibility != "" {
			t.Errorf("%s: linked: %+v", name, got)
		}
		if err := users.SettleLink(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := users.GetUser(ctx, u.ID); got.LinkOwed {
			t.Errorf("%s: settled: %+v", name, got)
		}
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
func tagVisibility(t *testing.T, p *People, hike, user string) social.Visibility {
	t.Helper()
	var m HikeParticipantModel
	if err := p.db.Select("visibility").First(&m, "hike_id = ? AND user_id = ?", hike, user).Error; err != nil {
		t.Fatal(err)
	}
	return social.Visibility(deref(m.Visibility))
}

// tag tags user on hike.
func tag(t *testing.T, db *gorm.DB, hike, user string) {
	t.Helper()
	if err := NewHikeRepository(db).AddParticipant(context.Background(), uuid.MustParse(hike), uuid.MustParse(user), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// The first profile kipitid's sync brings for an account that signed in before it takes its name, not a language kipitid
// has none of, and leaves the hikes without a cap: the account shows to no one new by itself (TestVisibilityTrial).
func TestPeopleFirstProfile(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewAccounts(p.db)
	sub := uuid.NewString()
	ana, err := users.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: uuid.NewString() + "@test.local",
		Language: string(domain.LanguageFrench)}, Visibility: social.VisibilityFriends}, accounts.ExternalIdentity{Issuer: issuer, Subject: sub})
	if err != nil {
		t.Fatal(err)
	}
	own, other := newHike(t, p.db, ana.ID), newHike(t, p.db, p.person(t, "Other").ID)
	tag(t, p.db, other, ana.ID)
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "at kipitid", Visibility: social.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetUser(ctx, ana.ID); got.Visibility != social.VisibilityFriends || got.VisibilityFrom != "link" ||
		got.KipitidVisibility != social.VisibilityPublic || got.Name != "at kipitid" || got.Language != string(domain.LanguageFrench) {
		t.Errorf("Ana: %+v", got)
	}
	if h, tagged := hikeVisibility(t, p, own), tagVisibility(t, p, other, ana.ID); h != "" || tagged != "" {
		t.Errorf("her hike is capped %q, her tag %q", h, tagged)
	}
}

// Someone who signs in ahead of the sync that brings them, once there was one, has nothing of their own to keep: they
// follow kipitid from their first profile.
func TestPeopleSignedInAheadOfTheSync(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewAccounts(p.db)
	if err := p.SetCursor(ctx, client.Cursor{Epoch: "e", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	sub := uuid.NewString()
	cy, err := users.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: uuid.NewString() + "@test.local"}},
		accounts.ExternalIdentity{Issuer: issuer, Subject: sub})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Cy", Visibility: social.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetUser(ctx, cy.ID); got.Visibility != social.VisibilityPublic || got.VisibilityFrom != "kipitid" {
		t.Errorf("Cy: %+v", got)
	}
}

// Someone's first sign-in under way as the sync brings them: the sync waits for it, then updates who it made instead of
// failing, which would leave out every change after theirs.
func TestPeopleSigningInDuringTheSync(t *testing.T) {
	ctx := t.Context()
	p, issuer := people(t)
	sub := uuid.NewString()
	signIn := p.db.Begin()
	defer signIn.Rollback()
	cy, err := NewAccounts(signIn).CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: uuid.NewString() + "@test.local"}},
		accounts.ExternalIdentity{Issuer: issuer, Subject: sub})
	if err != nil {
		t.Fatal(err)
	}
	synced := make(chan error, 1)
	go func() { synced <- p.UpsertUser(ctx, client.User{Subject: sub, Name: "Cy"}) }()
	waitingFor(t, p.db, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE 'INSERT INTO identities%'")
	if err := signIn.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-synced; err != nil {
		t.Fatal(err)
	}
	if got := p.user(t, sub); got.ID != cy.ID || got.Name != "Cy" {
		t.Errorf("Cy: %+v, signed in as %s", got, cy.ID)
	}
}

// Handing over takes over the person kipitid's sync made, with their name: the account keeps its own visibility, and
// the person's tags show as far as they did. All or nothing with the link.
func TestUserHandOverKeepsVisibility(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewAccounts(p.db)
	for _, c := range []struct{ local, kipitid social.Visibility }{
		{social.VisibilityPrivate, social.VisibilityFriends},
		{social.VisibilityFriends, social.VisibilityFriends},
		{social.VisibilityPublic, social.VisibilityPrivate},
	} {
		u := newAccount(t, p.db, domain.User{Account: accounts.Account{PasswordHash: "h"}, Visibility: c.local})
		own, other, theirs := newHike(t, p.db, u.ID), newHike(t, p.db, p.person(t, "Other").ID), newHike(t, p.db, p.person(t, "Other").ID)
		tag(t, p.db, other, u.ID)
		pers := p.person(t, "Person")
		tag(t, p.db, theirs, pers.ID)
		p.db.Model(&UserModel{}).Where("id = ?", pers.ID).Update("visibility", string(c.kipitid))
		if err := users.HandOver(ctx, accounts.ExternalIdentity{UserID: u.ID, Issuer: issuer, Subject: pers.Subject}); err != nil {
			t.Fatal(err)
		}
		if got, _ := users.GetUser(ctx, u.ID); got.Name != "Person" || got.Visibility != c.local {
			t.Errorf("%s here, %s at kipitid: %+v", c.local, c.kipitid, got)
		}
		if h, tagged := hikeVisibility(t, p, own), tagVisibility(t, p, other, u.ID); h != "" || tagged != "" {
			t.Errorf("%s here, %s at kipitid: the account's hike is capped %q, its tag %q", c.local, c.kipitid, h, tagged)
		}
		if got := tagVisibility(t, p, theirs, u.ID); got != c.kipitid {
			t.Errorf("%s here, %s at kipitid: the person's tag shows to %q", c.local, c.kipitid, got)
		}
	}

	// A hand over that fails changes nothing: of an account linked already, or of someone on kipitrek's subject.
	linkedAlready, err := users.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: uuid.NewString() + "@test.local"}},
		accounts.ExternalIdentity{Issuer: issuer, Subject: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	wide, taken := p.person(t, "Wide"), p.person(t, "Taken")
	if err := users.JoinUser(ctx, taken.ID, uuid.NewString()+"@test.local"); err != nil {
		t.Fatal(err)
	}
	fresh := newAccount(t, p.db, domain.User{})
	for name, i := range map[string]accounts.ExternalIdentity{
		"an account linked already":     {UserID: linkedAlready.ID, Issuer: issuer, Subject: wide.Subject},
		"someone on kipitrek's subject": {UserID: fresh.ID, Issuer: issuer, Subject: taken.Subject},
	} {
		if err := users.HandOver(ctx, i); !errors.Is(err, accounts.ErrConflict) {
			t.Fatalf("handing over %s: %v", name, err)
		}
		if got, _ := users.GetUser(ctx, i.UserID); got.Name != "" || got.LinkOwed {
			t.Errorf("after a failed hand over of %s: %+v", name, got)
		}
	}
	if _, err := users.GetUser(ctx, wide.ID); err != nil {
		t.Errorf("a failed hand over took the person over: %v", err)
	}
}

// Unlinked from kipitid, an account keeps the visibility in force, and forgets kipitid's and its picture.
func TestUserUnlinkForgetsKipitid(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewAccounts(p.db)
	sub := uuid.NewString()
	u := newAccount(t, p.db, domain.User{Account: accounts.Account{PasswordHash: "h"}, Visibility: social.VisibilityFriends})
	i, err := users.LinkOwedIdentity(ctx, accounts.ExternalIdentity{UserID: u.ID, Issuer: issuer, Subject: sub})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "U", Visibility: social.VisibilityFriends, Picture: "v1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := users.UnlinkIdentity(ctx, u.ID, i.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetUser(ctx, u.ID); got.Visibility != social.VisibilityFriends || got.KipitidVisibility != "" || got.Picture != "" || got.AvatarID != "" {
		t.Errorf("unlinked: %+v", got)
	}
}

// The lists through someone show only the hikes whose cap through them is one of those asked for, and each person
// tagged shows as far as the hike shows through them.
func TestHikeCaps(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	hikes := NewHikeRepository(p.db)
	ana, bo := p.person(t, "Ana"), p.person(t, "Bo") // showing to their friends
	own, tagged := newHike(t, p.db, ana.ID), newHike(t, p.db, bo.ID)
	tag(t, p.db, tagged, ana.ID)
	p.db.Model(&HikeModel{}).Where("id = ?", own).Update("visibility", "public")
	p.db.Model(&HikeParticipantModel{}).Where("hike_id = ?", tagged).Update("visibility", "private")

	for _, c := range []struct {
		shown []social.Visibility
		want  int
	}{{social.VisibleTo(social.RelationNone), 1}, {social.VisibleTo(social.RelationSelf), 2}} {
		list, err := hikes.ListByUser(ctx, uuid.Nil, uuid.MustParse(ana.ID), c.shown)
		if err != nil || len(list) != c.want {
			t.Errorf("hikes through Ana shown %v: %d, %v", c.shown, len(list), err)
		}
		tracks, err := hikes.ListTracks(ctx, uuid.Nil, uuid.MustParse(ana.ID), c.shown, 0)
		if err != nil || len(tracks) != c.want {
			t.Errorf("tracks through Ana shown %v: %d, %v", c.shown, len(tracks), err)
		}
	}
	ps, err := hikes.ListParticipants(ctx, uuid.Nil, uuid.MustParse(tagged))
	if err != nil || len(ps) != 1 || ps[0].Visibility != social.VisibilityPrivate {
		t.Errorf("tagged = %+v, %v", ps, err)
	}
	h, err := hikes.Find(ctx, uuid.MustParse(own))
	if err != nil || h.Visibility != social.VisibilityPublic || h.Owner.Visibility != social.VisibilityFriends {
		t.Errorf("own = %+v, %v", h, err)
	}
}
