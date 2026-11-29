//go:build integration

package main

// Connected to kipitid: people, friendships and profiles come from it (clienttest.NewKipitid, a fake kipitid with
// its /api/v1), through the real wire() on PostGIS. The client module's own journeys run against kipitid itself.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/config"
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
		a.db.Delete(&postgres.UserModel{}, "issuer = ?", k.URL)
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
	b := a.browser(t)
	b.email = strings.ToLower(u.Name) + "-" + uuid.NewString() + "@test.local"
	// A second ahead, which the app takes as now: auth_time is in seconds, and a sign-in in the same second as a
	// sign-out everywhere would read as before it.
	k.SignIn(&clienttest.User{Subject: u.Subject, Email: b.email, Name: u.Name, AuthTime: time.Now().Add(time.Second)})
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/" {
		t.Fatalf("%s signed in to %s", u.Name, at)
	}
	var me meJSON
	b.do(http.MethodGet, "/api/auth/me", nil, &me, http.StatusOK)
	b.id = me.ID
	return b
}

// userID is kipitrek's id of a person of kipitid's world.
func (a *testApp) userID(t *testing.T, k *clienttest.Kipitid, u kipitid.User) string {
	t.Helper()
	got, err := postgres.NewUserRepository(a.db).GetBySubject(context.Background(), k.URL, u.Subject)
	if err != nil {
		t.Fatalf("%s: %v", u.Name, err)
	}
	return got.ID.String()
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
	users, friendships := postgres.NewUserRepository(a.db), postgres.NewFriendshipRepository(a.db)
	ana, bo, cy := person(k, "Ana"), person(k, "Bo"), person(k, "Cy")
	trek := map[string]string{}
	for _, u := range []kipitid.User{ana, bo, cy} {
		id := uuid.New()
		trek[u.Name] = id.String()
		if err := users.Create(ctx, &domain.User{ID: id, Email: u.Subject + "@test.local", Name: u.Name, Visibility: social.VisibilityPrivate,
			Issuer: k.URL, Subject: u.Subject, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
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

// Friend buttons go to kipitid, and the app pulls before it answers: both sides see the change at once. Someone
// not on kipitrek yet can be asked too, by the id their profile link has.
func TestAPIKipitidFriends(t *testing.T) {
	a, k := connected(t)
	ana := a.join(t, k, person(k, "Ana"))
	bo := a.join(t, k, person(k, "Bo"))
	cy := person(k, "Cy")
	var cfg struct{ Kipitid bool }
	a.visitor(t).do(http.MethodGet, "/api/config", nil, &cfg, http.StatusOK)
	if !cfg.Kipitid {
		t.Error("the config doesn't say kipitid")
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

// subject is the kipitid subject of kipitrek's user id.
func (a *testApp) subject(t *testing.T, id string) string {
	t.Helper()
	u, err := postgres.NewUserRepository(a.db).GetByID(context.Background(), uuid.MustParse(id))
	if err != nil {
		t.Fatal(err)
	}
	return u.Subject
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
		c.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	}
	again := a.join(t, k, anaAt)
	a.sync(t)
	again.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusOK)
}

// A friendship from before with an account made here, which kipitid doesn't hold, can still be ended, from either
// side; a new one can't be asked.
func TestAPIKipitidRemoveLocalFriend(t *testing.T) {
	a, k := connected(t)
	bo := a.join(t, k, person(k, "Bo"))
	dee, eve := a.signUp(t), a.signUp(t)
	friends := postgres.NewFriendshipRepository(a.db)
	for _, f := range []social.Friendship{{RequesterID: dee.id, AddresseeID: bo.id}, {RequesterID: bo.id, AddresseeID: eve.id}} {
		f.CreatedAt = time.Now()
		if err := friends.CreateFriendship(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
	if err := friends.AcceptFriendship(context.Background(), dee.id, bo.id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := bo.connections(); !slices.Equal(ids(got.Friends), []string{dee.id}) || !slices.Equal(ids(got.Outgoing), []string{eve.id}) {
		t.Fatalf("Bo's connections before: %+v", got)
	}
	bo.do(http.MethodDelete, "/api/social/friends/"+dee.id, nil, nil, http.StatusNoContent)
	eve.do(http.MethodDelete, "/api/social/friends/"+bo.id, nil, nil, http.StatusNoContent)
	if got := bo.connections(); len(got.Friends)+len(got.Incoming)+len(got.Outgoing) != 0 {
		t.Errorf("Bo's connections: %+v", got)
	}
	dee.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, nil, http.StatusNotFound)
	bo.do(http.MethodPut, "/api/social/friends/"+dee.id, nil, nil, http.StatusNotFound)
}

// A ban at kipitid while a sign-in waits in the link step refuses it: the account stays as it was.
func TestAPIKipitidBanHeldLink(t *testing.T) {
	a, k := connected(t)
	dee := a.signUp(t)
	deeAt := person(k, "Dee")
	a.sync(t)
	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	deeAt.Banned = true
	k.SetUser(deeAt)
	a.sync(t)
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusGone); code != "link_expired" {
		t.Errorf("banned while held: %q", code)
	}
	b.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	dee.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusOK) // not linked: her password still signs her in
	if s := a.subject(t, dee.id); s != "" {
		t.Errorf("linked to %q", s)
	}
}

// A ban an admin here put on a person of kipitid's world holds once they link an account from before.
func TestAPIKipitidBannedPersonLinks(t *testing.T) {
	a, k := connected(t)
	dee := a.signUp(t)
	deeAt := person(k, "Dee")
	a.sync(t)
	at := time.Now()
	if err := postgres.NewUserRepository(a.db).SetBan(context.Background(), uuid.MustParse(a.userID(t, k, deeAt)), &at, "spam"); err != nil {
		t.Fatal(err)
	}
	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusForbidden); code != "banned" {
		t.Errorf("banned here: %q", code)
	}
	b.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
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
	ana.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	bo.do(http.MethodGet, "/api/hikes/"+hike.ID, nil, nil, http.StatusNotFound)
	bo.do(http.MethodGet, "/api/users/"+ana.id, nil, nil, http.StatusNotFound)
	if got := bo.connections(); len(got.Friends) != 0 {
		t.Errorf("Bo's friends: %+v", got)
	}
	bo.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusOK)
}

// The profile is kipitid's: the settings change it there and read it back at once, kipitrek's checks first; a change
// made at kipitid comes with the next pull.
func TestAPIKipitidProfile(t *testing.T) {
	a, k := connected(t)
	anaAt := person(k, "Ana")
	ana := a.join(t, k, anaAt)
	var me struct{ Name, Visibility, Language string }
	ana.do(http.MethodPatch, "/api/me", map[string]string{"name": "Ana K", "visibility": "public", "language": "fr"}, &me, http.StatusOK)
	if me.Name != "Ana K" || me.Visibility != "public" || me.Language != "fr" {
		t.Errorf("read back %+v", me)
	}
	if u, _ := k.User(anaAt.Subject); u.Name != "Ana K" || u.Visibility != social.VisibilityPublic || u.Language != "fr" {
		t.Errorf("kipitid has %+v", u)
	}
	if code := ana.errorCode(http.MethodPatch, "/api/me", map[string]string{"name": strings.Repeat("a", 101)}, http.StatusBadRequest); code != "too_long" {
		t.Errorf("a long name: %q", code)
	}

	anaAt.Name, anaAt.Visibility = "Ana at kipitid", social.VisibilityPrivate
	k.SetUser(anaAt)
	a.sync(t)
	ana.do(http.MethodGet, "/api/auth/me", nil, &me, http.StatusOK)
	if me.Name != "Ana at kipitid" || me.Visibility != "private" {
		t.Errorf("after kipitid's change: %+v", me)
	}
}

// roundTripper is an http.RoundTripper of a func.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Dee had an account here and a friend, Bo; at kipitid she has another, Cy, from another app, so the app had her as
// not on kipitrek yet. Her first sign-in at kipitid asks for her old password, and linking pushes Bo to kipitid
// and keeps Cy: one account with both. While kipitid can't take Bo, the link fails and she tries again.
func TestAPIKipitidLink(t *testing.T) {
	var down atomic.Bool
	providerHTTP = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if down.Load() && strings.HasSuffix(r.URL.Path, "/import/friendships") {
			return nil, errors.New("kipitid is down")
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	t.Cleanup(func() { providerHTTP = nil })
	a, k := connected(t)
	bo := a.join(t, k, person(k, "Bo"))
	dee := a.signUp(t)
	dee.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, nil, http.StatusNotFound) // not at kipitid: no friend buttons
	if err := postgres.NewFriendshipRepository(a.db).CreateFriendship(context.Background(),
		social.Friendship{RequesterID: dee.id, AddresseeID: bo.id, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	deeAt := person(k, "Dee")
	cy := person(k, "Cy")
	if err := k.Befriend(cy.Subject, deeAt.Subject, true); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	down.Store(true)
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusServiceUnavailable); code != kipitid.ErrUnavailable.Code {
		t.Errorf("kipitid down: %q", code)
	}
	// Linked: the password is no use any more, and no session starts until kipitid holds her friendships.
	dee.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	again := a.browser(t)
	if at := again.visit(kipitid.StartPath); at.String() != appURL+"/login?error="+kipitid.ErrUnavailable.Code {
		t.Errorf("signing in again while kipitid is down landed on %s", at)
	}
	again.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
	// Meanwhile Cy unfriends her in another app: the retry mustn't bring it back.
	unfriend(t, k, cy.Subject, deeAt.Subject)
	a.sync(t)
	down.Store(false)
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, http.StatusNoContent)
	var me meJSON
	b.do(http.MethodGet, "/api/auth/me", nil, &me, http.StatusOK)
	if me.ID != dee.id || !me.AtProvider {
		t.Fatalf("linked as %+v", me)
	}
	got := b.connections()
	if len(got.Friends) != 0 || !slices.Equal(ids(got.Outgoing), []string{bo.id}) {
		t.Errorf("Dee's connections: %+v", got)
	}
	if got, want := atKipitid(k), []string{deeAt.Subject + ">" + a.subject(t, bo.id)}; !slices.Equal(got, want) {
		t.Errorf("kipitid has %q, want %q", got, want)
	}
	again.visit(kipitid.StartPath)
	again.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusOK)
}

// unfriend is from unfriending to at kipitid, in another app.
func unfriend(t *testing.T, k *clienttest.Kipitid, from, to string) {
	t.Helper()
	body, _ := json.Marshal(kipitid.FriendshipRequest{From: from, To: to})
	req, _ := http.NewRequest(http.MethodDelete, k.URL+"/api/v1/friendships", bytes.NewReader(body))
	req.SetBasicAuth(k.ClientID, k.ClientSecret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		t.Fatalf("unfriending at kipitid: %d", res.StatusCode)
	}
}

func sorted(s []string) []string {
	slices.Sort(s)
	return s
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
	ana.do(http.MethodGet, "/api/auth/me", nil, nil, http.StatusUnauthorized)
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

// An app that synced with kipitid refuses to start when its provider no longer says it is kipitid: running
// disconnected would serve the stale copy as the app's own friends.
func TestAPIKipitidGoneRefusesToStart(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	cfg := &config.Config{SessionTTL: time.Hour, AppURL: appURL}
	withOIDC(idp, false)(cfg)
	if _, err := wire(ctx, cfg, db, &inbox{last: map[string]string{}}); err != nil {
		t.Fatalf("never connected: %v", err)
	}
	if err := postgres.NewPeople(db, idp.URL).SetCursor(ctx, kipitid.Cursor{Epoch: "epoch-1", Seq: 3}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM kipitid_cursors WHERE issuer = ?", idp.URL) })
	if _, err := wire(ctx, cfg, db, &inbox{last: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "kipitid") {
		t.Errorf("synced before, now disconnected: %v", err)
	}
}
