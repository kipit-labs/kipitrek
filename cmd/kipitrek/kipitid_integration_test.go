//go:build integration

package main

// Connected to kipitid: people, friendships and profiles come from it (clienttest.NewKipitid, a fake kipitid with
// its /api/v1), through the real wire() on PostGIS. The client module's own journeys run against kipitid itself.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// connected serves the app connected to a new fake kipitid, and removes whoever it synced when the test ends.
func connected(t *testing.T) (*testApp, *clienttest.Kipitid) {
	t.Helper()
	k := clienttest.NewKipitid(t, "kipitrek", oidcSecret)
	a := newTestApp(t, withOIDC(k.Provider, false))
	if a.puller == nil {
		t.Fatal("not connected to kipitid")
	}
	k.PokeURL = a.url + kipitid.PokePath
	t.Cleanup(func() {
		a.db.Exec("DELETE FROM users WHERE id IN (SELECT user_id FROM identities WHERE issuer = ?)", k.URL)
		a.db.Exec("DELETE FROM kipitid_cursors WHERE issuer = ?", k.URL)
	})
	return a, k
}

// sync pulls kipitid's changes, as a poke or the app's timer would.
func (a *testApp) sync(t *testing.T) {
	t.Helper()
	if err := a.puller.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// person is someone of kipitid's world who isn't on kipitrek (yet).
func person(k *clienttest.Kipitid, name string) kipitid.User {
	u := kipitid.User{Subject: "sub-" + uuid.NewString(), Name: name, Visibility: social.VisibilityFriends}
	k.SetUser(u)
	return u
}

// join signs u in to kipitrek at kipitid, in a new browser.
func (a *testApp) join(t *testing.T, k *clienttest.Kipitid, u kipitid.User) *client {
	t.Helper()
	return a.joinFrom(t, k, u, "", time.Now().Add(time.Second))
}

// joinFrom signs u in to kipitrek, in a new browser, from their kipitid session sid that last checked who they are
// at authTime. A second ahead of now is now for the app: auth_time is in seconds, and a sign-in in the same second as
// a sign-out everywhere would read as before it.
func (a *testApp) joinFrom(t *testing.T, k *clienttest.Kipitid, u kipitid.User, sid string, authTime time.Time) *client {
	t.Helper()
	b := a.browser(t)
	b.email = strings.ToLower(u.Name) + "-" + uuid.NewString() + "@test.local"
	k.SignIn(&clienttest.User{Subject: u.Subject, Email: b.email, Name: u.Name, AuthTime: authTime, SID: sid})
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/" {
		t.Fatalf("%s signed in to %s", u.Name, at)
	}
	b.id = b.me().ID
	return b
}

// userID is kipitrek's id of a person of kipitid's world.
func (a *testApp) userID(t *testing.T, k *clienttest.Kipitid, u kipitid.User) string {
	t.Helper()
	id, err := postgres.NewPeople(a.db, k.URL).UserID(context.Background(), u.Subject)
	if err != nil {
		t.Fatalf("%s: %v", u.Name, err)
	}
	return id
}

// signedInBefore is u's account made when they signed in to kipitrek at kipitid before kipitrek pulled from it.
func signedInBefore(t *testing.T, a *testApp, k *clienttest.Kipitid, u kipitid.User, v social.Visibility) domain.User {
	t.Helper()
	got, err := postgres.NewAccounts(a.db).CreateExternalUser(context.Background(), domain.User{Account: accounts.Account{
		Email: u.Subject + "@test.local", Name: u.Name}, Visibility: v}, accounts.ExternalIdentity{Issuer: k.URL, Subject: u.Subject})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

type personJSON struct{ ID, Name string }

type connectionsJSON struct{ Friends, Incoming, Outgoing []personJSON }

func (c *client) connections() connectionsJSON {
	c.t.Helper()
	var out connectionsJSON
	c.do(http.MethodGet, "/api/social/connections", nil, &out, http.StatusOK)
	return out
}

func ids(ps []personJSON) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.ID)
	}
	slices.Sort(out)
	return out
}

// atKipitid is kipitid's friendships, "requester>addressee" with "+" when accepted, sorted.
func atKipitid(k *clienttest.Kipitid) []string {
	out := []string{}
	for _, f := range k.Friendships() {
		s := f.Requester + ">" + f.Addressee
		if f.Accepted {
			s += "+"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// The first sync pushes the friendships kipitrek had between people already signing in at kipitid, which kipitid
// merges; one with an account of kipitrek's own stays here only. Everyone else of the world gets a row, not on
// kipitrek yet.
func TestAPIKipitidFirstSyncImports(t *testing.T) {
	a, k := connected(t)
	ctx := context.Background()
	friendships := postgres.NewFriendshipRepository(a.db)
	ana, bo, cy := person(k, "Ana"), person(k, "Bo"), person(k, "Cy")
	trek := map[string]string{}
	for _, u := range []kipitid.User{ana, bo, cy} {
		trek[u.Name] = signedInBefore(t, a, k, u, social.VisibilityPrivate).ID
	}
	local := a.signUp(t)
	for _, f := range []struct {
		from, to string
		accepted bool
	}{{trek["Ana"], trek["Bo"], true}, {trek["Cy"], trek["Ana"], false}, {local.id, trek["Ana"], true}} {
		if err := friendships.CreateFriendship(ctx, social.Friendship{RequesterID: f.from, AddresseeID: f.to, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if f.accepted {
			if err := friendships.AcceptFriendship(ctx, f.from, f.to, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	dee := person(k, "Dee")

	a.sync(t)
	want := []string{ana.Subject + ">" + bo.Subject + "+", cy.Subject + ">" + ana.Subject}
	slices.Sort(want)
	if got := atKipitid(k); !slices.Equal(got, want) {
		t.Errorf("kipitid has %q, want %q", got, want)
	}
	cs, err := friendships.ListConnections(ctx, trek["Ana"])
	if err != nil || len(cs) != 3 {
		t.Errorf("Ana's connections here: %+v, %v", cs, err)
	}
	var card struct {
		Name   string
		Joined bool
	}
	local.do(http.MethodGet, "/api/users/"+a.userID(t, k, dee), nil, &card, http.StatusOK)
	if card.Name != "Dee" || card.Joined {
		t.Errorf("Dee, not on kipitrek yet: %+v", card)
	}
	local.do(http.MethodGet, "/api/users/"+trek["Ana"], nil, &card, http.StatusOK)
	if !card.Joined {
		t.Errorf("Ana is on kipitrek: %+v", card)
	}
}

// Who asked is data: the first sync sends it for an accepted friendship too, though the app lists the one asked first
// (by subject).
func TestAPIKipitidFirstSyncKeepsRequester(t *testing.T) {
	a, k := connected(t)
	ctx := context.Background()
	friendships := postgres.NewFriendshipRepository(a.db)
	asked, asker := "sub-0-"+uuid.NewString(), "sub-f-"+uuid.NewString()
	id := map[string]string{}
	for _, sub := range []string{asked, asker} {
		u := kipitid.User{Subject: sub, Name: sub[:5], Visibility: social.VisibilityFriends}
		k.SetUser(u)
		id[sub] = signedInBefore(t, a, k, u, social.VisibilityFriends).ID
	}
	if err := friendships.CreateFriendship(ctx, social.Friendship{RequesterID: id[asker], AddresseeID: id[asked], CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := friendships.AcceptFriendship(ctx, id[asker], id[asked], time.Now()); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	if got, want := atKipitid(k), []string{asker + ">" + asked + "+"}; !slices.Equal(got, want) {
		t.Errorf("kipitid has %q, want %q", got, want)
	}
}

// Accounts signed in at kipitid before kipitrek pulled from it keep their own visibility at the first sync when kipitid's
// is wider, so the friendships the same sync brings show their hikes to no one new.
func TestAPIKipitidFirstSyncKeepsHikes(t *testing.T) {
	a, k := connected(t)
	ctx := context.Background()
	boAt, deeAt := person(k, "Bo"), person(k, "Dee")
	if err := k.Befriend(boAt.Subject, deeAt.Subject, true); err != nil {
		t.Fatal(err)
	}
	dee := signedInBefore(t, a, k, deeAt, social.VisibilityPrivate)
	h := &domain.Hike{ID: uuid.New(), UserID: uuid.MustParse(dee.ID), Name: "Before", CreatedAt: time.Now(),
		Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
	if err := postgres.NewHikeRepository(a.db).Create(ctx, h); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	bo := a.join(t, k, boAt)
	var card struct{ Visibility string }
	bo.do(http.MethodGet, "/api/social/people/"+dee.ID, nil, &card, http.StatusOK)
	if card.Visibility != "private" {
		t.Errorf("Dee's profile is %q, want her own", card.Visibility)
	}
	var page struct{ Hikes []hikeJSON }
	if bo.do(http.MethodGet, "/api/feed", nil, &page, http.StatusOK); len(page.Hikes) != 0 {
		t.Errorf("Bo is fed Dee's hikes: %+v", page.Hikes)
	}
	bo.do(http.MethodGet, "/api/users/"+dee.ID+"/hikes", nil, nil, http.StatusNotFound)
	bo.do(http.MethodGet, "/api/hikes/"+h.ID.String(), nil, nil, http.StatusNotFound)
}

// Friend buttons go to kipitid, and the app pulls before it answers: both sides see the change at once. Someone
// not on kipitrek yet can be asked too, by the id their profile link has.
func TestAPIKipitidFriends(t *testing.T) {
	a, k := connected(t)
	ana := a.join(t, k, person(k, "Ana"))
	bo := a.join(t, k, person(k, "Bo"))
	cy := person(k, "Cy")
	if !a.visitor(t).state().Kipitid {
		t.Error("the state doesn't say kipitid")
	}
	a.visitor(t).do(http.MethodPost, kipitid.PokePath, nil, nil, http.StatusAccepted)
	if err := k.Poke(); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	var rel social.RelationReply
	ana.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, &rel, http.StatusOK)
	if rel.Relation != social.RelationOutgoing {
		t.Errorf("Ana asks Bo: %q", rel.Relation)
	}
	if got := bo.connections(); !slices.Equal(ids(got.Incoming), []string{ana.id}) {
		t.Fatalf("Bo's requests: %+v", got)
	}
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, &rel, http.StatusOK)
	if got := ana.connections(); rel.Relation != social.RelationFriends || !slices.Equal(ids(got.Friends), []string{bo.id}) {
		t.Fatalf("Bo accepts: %q; Ana's friends %+v", rel.Relation, got)
	}
	if got := atKipitid(k); len(got) != 1 || !strings.HasSuffix(got[0], "+") {
		t.Errorf("kipitid has %q", got)
	}

	cyID := a.userID(t, k, cy)
	ana.do(http.MethodPut, "/api/social/friends/"+cyID, nil, &rel, http.StatusOK)
	if got := ana.connections(); !slices.Equal(ids(got.Outgoing), []string{cyID}) {
		t.Errorf("Ana asked Cy: %+v", got)
	}
	if code := ana.errorCode(http.MethodPut, "/api/social/friends/"+ana.id, nil, http.StatusBadRequest); code != social.CodeSelfFriend {
		t.Errorf("befriending herself: %q", code)
	}

	bo.do(http.MethodDelete, "/api/social/friends/"+ana.id, nil, nil, http.StatusNoContent)
	if got := ana.connections(); len(got.Friends) != 0 {
		t.Errorf("unfriended, Ana still has %+v", got)
	}
	// Another app's change comes with the next pull.
	if err := k.Befriend(cy.Subject, a.subject(t, bo.id), true); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	if got := bo.connections(); !slices.Equal(ids(got.Friends), []string{cyID}) {
		t.Errorf("Bo and Cy: %+v", got)
	}
}

// subject is the kipitid subject of kipitrek's user id, "" for none.
func (a *testApp) subject(t *testing.T, id string) string {
	t.Helper()
	var subjects []string
	if err := a.db.Raw("SELECT subject FROM identities WHERE user_id = ?", id).Scan(&subjects).Error; err != nil {
		t.Fatal(err)
	}
	if len(subjects) == 0 {
		return ""
	}
	return subjects[0]
}

// A ban and a sign-out everywhere at kipitid end the person's sessions here; signing in again after works.
func TestAPIKipitidSessions(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	ana, phone := a.join(t, k, anaAt), a.join(t, k, anaAt)
	boAt := person(k, "Bo")
	bo := a.join(t, k, boAt)

	k.SignOutEverywhere(anaAt.Subject)
	boAt.Banned = true
	k.SetUser(boAt)
	a.sync(t)
	for _, c := range []*client{ana, phone, bo} {
		c.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	}
	again := a.join(t, k, anaAt)
	a.sync(t)
	again.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)

	// The ban is kept, refused at sign-in; lifted, Bo signs in again.
	if u, err := postgres.NewAccounts(a.db).GetUser(context.Background(), a.userID(t, k, boAt)); err != nil || !u.KipitidBanned {
		t.Errorf("ban not kept: %+v, %v", u, err)
	}
	k.SignIn(&clienttest.User{Subject: boAt.Subject, Email: bo.email, Name: "Bo", AuthTime: time.Now().Add(time.Second)})
	if at := a.browser(t).visit(kipitid.StartPath); at.String() != appURL+"/login?external_error="+accounts.CodeBanned {
		t.Errorf("banned sign-in landed on %s", at)
	}
	boAt.Banned = false
	k.SetUser(boAt)
	a.sync(t)
	a.join(t, k, boAt).do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)
}

// Signing out of one kipitid session ends only the sessions signed in from it here, and those from before kipitrek
// kept which one (none recorded): the person's other kipitid sessions stay signed in, and sign in again.
func TestAPIKipitidSignOutOneSession(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	a.sync(t) // the sign-out comes as a change: a snapshot doesn't say which session ended, and ends them all
	signedIn := time.Now().Add(-time.Minute)
	laptop, phone, old := a.joinFrom(t, k, anaAt, "s1", signedIn), a.joinFrom(t, k, anaAt, "s2", signedIn),
		a.joinFrom(t, k, anaAt, "", signedIn)

	k.SignOut(anaAt.Subject, "s1")
	a.sync(t)
	laptop.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	old.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	phone.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)
	a.joinFrom(t, k, anaAt, "s2", signedIn).do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)
}

// A user deleted at kipitid goes with their data, even when the app only learns it from a snapshot (kipitid was
// restored); their friends stay, without them.
func TestAPIKipitidDeletedInSnapshot(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	ana := a.join(t, k, anaAt)
	bo := a.join(t, k, person(k, "Bo"))
	a.sync(t)
	hike := ana.upload("track.gpx", "")
	ana.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, nil, http.StatusOK)
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, nil, http.StatusOK)

	k.DeleteUser(anaAt.Subject)
	k.NewEpoch()
	a.sync(t)
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	bo.do(http.MethodGet, "/api/hikes/"+hike.ID, nil, nil, http.StatusNotFound)
	bo.do(http.MethodGet, "/api/users/"+ana.id, nil, nil, http.StatusNotFound)
	if got := bo.connections(); len(got.Friends) != 0 {
		t.Errorf("Bo's friends: %+v", got)
	}
	bo.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)
}

// The name and language are kipitid's, edited on its account page: kipitrek has no settings for them (404), and a change
// made at kipitid comes with the next pull. The visibility follows kipitid's until one is picked here, which kipitid isn't
// told and doesn't change, and follows it again when asked.
func TestAPIKipitidProfile(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	ana := a.join(t, k, anaAt)
	for _, change := range []map[string]string{{"name": "Ana K"}, {"name": "Ana K", "visibility": "public"}, {"language": "fr"}} {
		if code := ana.errorCode(http.MethodPatch, "/api/me", change, http.StatusNotFound); code != "not_found" {
			t.Errorf("%v: %q", change, code)
		}
	}
	if u, _ := k.User(anaAt.Subject); u.Name != "Ana" || u.Visibility != social.VisibilityFriends || u.Language != "" {
		t.Errorf("kipitid has %+v", u)
	}
	// An account made here and not linked keeps its own.
	bo := a.signUp(t)
	bo.do(http.MethodPatch, "/api/me", map[string]string{"name": "Bo"}, nil, http.StatusOK)
	bo.do(http.MethodPatch, "/api/me", map[string]any{"visibility": nil}, nil, http.StatusNotFound)

	anaAt.Name, anaAt.Visibility = "Ana at kipitid", social.VisibilityPrivate
	k.SetUser(anaAt)
	a.sync(t)
	check := func(when string, v, kipitids social.Visibility, from string) {
		t.Helper()
		if me := ana.me(); me.Name != "Ana at kipitid" || me.Visibility != v || me.KipitidVisibility != kipitids || me.VisibilityFrom != from {
			t.Errorf("%s: %+v", when, me)
		}
	}
	check("after kipitid's change", social.VisibilityPrivate, social.VisibilityPrivate, "kipitid")

	var me domain.User
	ana.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "private"}, &me, http.StatusOK)
	if me.VisibilityFrom != "app" {
		t.Errorf("the answer to picking the one in force: %+v", me)
	}
	anaAt.Visibility = social.VisibilityPublic
	k.SetUser(anaAt)
	a.sync(t)
	check("picked here, then wider at kipitid", social.VisibilityPrivate, social.VisibilityPublic, "app")
	ana.errorCode(http.MethodPatch, "/api/me", map[string]string{"visibility": "everyone"}, http.StatusBadRequest)
	ana.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "friends"}, nil, http.StatusOK)
	check("friends here", social.VisibilityFriends, social.VisibilityPublic, "app")
	if u, _ := k.User(anaAt.Subject); u.Visibility != social.VisibilityPublic {
		t.Errorf("kipitid was told: %+v", u)
	}
	ana.do(http.MethodPatch, "/api/me", map[string]any{"visibility": nil}, nil, http.StatusOK)
	check("same as kipitid", social.VisibilityPublic, social.VisibilityPublic, "kipitid")
}

// Connected, deleting the account leaves kipitrek only: the hikes go, the person stays, with their friends, as
// someone not on kipitrek yet, until they sign in again.
func TestAPIKipitidLeave(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	ana := a.join(t, k, anaAt)
	bo := a.join(t, k, person(k, "Bo"))
	a.sync(t)
	ana.upload("track.gpx", "")
	ana.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, nil, http.StatusOK)
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, nil, http.StatusOK)

	ana.do(http.MethodDelete, "/api/me", map[string]string{"password": ""}, nil, http.StatusNoContent)
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	var card struct{ Joined bool }
	bo.do(http.MethodGet, "/api/users/"+ana.id, nil, &card, http.StatusOK)
	var hikes []hikeJSON
	bo.do(http.MethodGet, "/api/users/"+ana.id+"/hikes", nil, &hikes, http.StatusOK)
	if card.Joined || len(hikes) != 0 || !slices.Equal(ids(bo.connections().Friends), []string{ana.id}) {
		t.Errorf("Ana left: %+v, hikes %+v, Bo's %+v", card, hikes, bo.connections())
	}
	if _, ok := k.User(anaAt.Subject); !ok {
		t.Error("leaving kipitrek deleted Ana at kipitid")
	}

	back := a.join(t, k, anaAt)
	if back.id != ana.id {
		t.Errorf("back as %s, was %s", back.id, ana.id)
	}
	bo.do(http.MethodGet, "/api/users/"+ana.id, nil, &card, http.StatusOK)
	if !card.Joined {
		t.Error("Ana is back on kipitrek")
	}
}
