//go:build integration

package main

// The link step connected to kipitid, and what keeps it safe: bans, sign-outs everywhere, kipitid unreachable.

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

	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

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
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusBadRequest); code != accounts.CodeProviderUnavailable {
		t.Errorf("kipitid down: %q", code)
	}
	// Linked: the password is no use any more, and no session starts until kipitid holds her friendships.
	dee.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	again := a.browser(t)
	if at := again.visit(kipitid.StartPath); at.String() != appURL+"/login?external_error="+accounts.CodeProviderUnavailable {
		t.Errorf("signing in again while kipitid is down landed on %s", at)
	}
	again.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	// Meanwhile Cy unfriends her in another app: the retry mustn't bring it back.
	unfriend(t, k, cy.Subject, deeAt.Subject)
	a.sync(t)
	down.Store(false)
	// The link is made: trying again is signing in again at kipitid, not the link step.
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusBadRequest); code != accounts.CodeLinkExpired {
		t.Errorf("the link step again: %q", code)
	}
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/" {
		t.Fatalf("signing in again landed on %s", at)
	}
	if st := b.state(); st.User == nil || st.User.ID != dee.id || !st.AtProvider {
		t.Fatalf("linked as %+v", st)
	}
	got := b.connections()
	if len(got.Friends) != 0 || !slices.Equal(ids(got.Outgoing), []string{bo.id}) {
		t.Errorf("Dee's connections: %+v", got)
	}
	if got, want := atKipitid(k), []string{deeAt.Subject + ">" + a.subject(t, bo.id)}; !slices.Equal(got, want) {
		t.Errorf("kipitid has %q, want %q", got, want)
	}
	again.visit(kipitid.StartPath)
	profile := again.me()
	// Neither tells the other who sees her hikes: she keeps what she had on each.
	if u, _ := k.User(deeAt.Subject); u.Visibility != social.VisibilityFriends || profile.Visibility != social.VisibilityPrivate {
		t.Errorf("kipitid has %+v, kipitrek %+v", u, profile)
	}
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
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusForbidden); code != accounts.CodeBanned {
		t.Errorf("banned while held: %q", code)
	}
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	dee.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK) // not linked: her password still signs her in
	if s := a.subject(t, dee.id); s != "" {
		t.Errorf("linked to %q", s)
	}
}

// A ban an admin here put on a person of kipitid's world holds for the account from before with their email: their
// sign-in at kipitid is refused before any link step, and links nothing.
func TestAPIKipitidBannedPersonLinks(t *testing.T) {
	a, k := connected(t)
	dee := a.signUp(t)
	deeAt := person(k, "Dee")
	a.sync(t)
	at := time.Now()
	if err := postgres.NewAccounts(a.db).SetBan(context.Background(), a.userID(t, k, deeAt), &at, "spam"); err != nil {
		t.Fatal(err)
	}
	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/login?external_error="+accounts.CodeBanned {
		t.Fatalf("Dee landed on %s", at)
	}
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusBadRequest); code != accounts.CodeLinkExpired {
		t.Errorf("the link step: %q", code)
	}
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	if s := a.subject(t, dee.id); s != "" {
		t.Errorf("linked to %q", s)
	}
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
	closeDB(t, db)
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	cfg := &config.Config{AppURL: appURL}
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

// roundTripper is an http.RoundTripper of a func.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// seesHikes is the ids of userID's hikes viewer sees: on their profile, on their map, and in viewer's feed.
func seesHikes(viewer *client, userID string) (list, tracks, feed []string) {
	viewer.t.Helper()
	var hikes []hikeJSON
	viewer.do(http.MethodGet, "/api/users/"+userID+"/hikes", nil, &hikes, http.StatusOK)
	for _, h := range hikes {
		list = append(list, h.ID)
	}
	var fc struct {
		Features []struct{ Properties struct{ ID string } }
	}
	viewer.do(http.MethodGet, "/api/users/"+userID+"/hikes/tracks", nil, &fc, http.StatusOK)
	for _, f := range fc.Features {
		tracks = append(tracks, f.Properties.ID)
	}
	var page struct{ Hikes []hikeJSON }
	viewer.do(http.MethodGet, "/api/feed", nil, &page, http.StatusOK)
	for _, h := range page.Hikes {
		feed = append(feed, h.ID)
	}
	return list, tracks, feed
}

// Dee's account here is private; at kipitid she shows to her friends, Bo among them. Linked, she stays private here: Bo
// sees none of her hikes until she asks for the same as kipitid.
func TestAPIKipitidLinkKeepsHikes(t *testing.T) {
	a, k := connected(t)
	boAt := person(k, "Bo")
	bo := a.join(t, k, boAt)
	dee := a.signUp(t)
	old := dee.upload("track.gpx", "")
	deeAt := person(k, "Dee")
	if err := k.Befriend(boAt.Subject, deeAt.Subject, true); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, http.StatusOK)
	if me := b.me(); me.ID != dee.id || me.Visibility != social.VisibilityPrivate || me.KipitidVisibility != social.VisibilityFriends || me.VisibilityFrom != "link" {
		t.Fatalf("linked as %+v", me)
	}
	bo.do(http.MethodGet, "/api/users/"+dee.id+"/hikes", nil, nil, http.StatusNotFound)
	bo.do(http.MethodGet, "/api/hikes/"+old.ID, nil, nil, http.StatusNotFound)
	bo.do(http.MethodPut, "/api/hikes/"+old.ID+"/kudos", nil, nil, http.StatusNotFound)

	b.do(http.MethodPatch, "/api/me", map[string]any{"visibility": nil}, nil, http.StatusOK)
	if list, tracks, feed := seesHikes(bo, dee.id); !slices.Equal(list, []string{old.ID}) ||
		!slices.Equal(tracks, []string{old.ID}) || !slices.Equal(feed, []string{old.ID}) {
		t.Errorf("Bo sees %v, %v, %v; want %s", list, tracks, feed, old.ID)
	}
}

// Dee's hikes here are public, and she keeps to herself at kipitid, whose sync had made her already: from the link on her
// hikes are hidden, though kipitid sends nothing more of her. The link holds until a whole sync ended: before, what kipitrek
// knows of her may be out of date.
func TestAPIKipitidLinkTakesTheStricter(t *testing.T) {
	var down atomic.Bool
	providerHTTP = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if down.Load() && strings.HasSuffix(r.URL.Path, "/changes") {
			return nil, errors.New("kipitid is down")
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	t.Cleanup(func() { providerHTTP = nil })
	a, k := connected(t)
	dee := a.signUp(t)
	if err := a.db.Exec("UPDATE users SET visibility = 'public' WHERE id = ?", dee.id).Error; err != nil {
		t.Fatal(err)
	}
	hike := "/api/hikes/" + dee.upload("track.gpx", "").ID
	deeAt := person(k, "Dee")
	deeAt.Visibility = social.VisibilityPrivate
	k.SetUser(deeAt)
	a.sync(t)
	a.visitor(t).do(http.MethodGet, hike, nil, nil, http.StatusOK)

	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	down.Store(true)
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusBadRequest); code != accounts.CodeProviderUnavailable {
		t.Errorf("no sync: %q", code)
	}
	if u, err := postgres.NewAccounts(a.db).GetUser(context.Background(), dee.id); err != nil || !u.LinkOwed || u.KipitidVisibility != "" {
		t.Errorf("settled without a sync: %+v, %v", u, err)
	}
	down.Store(false)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/" {
		t.Fatalf("signing in again landed on %s", at)
	}
	a.visitor(t).do(http.MethodGet, hike, nil, nil, http.StatusNotFound)
	if me := b.me(); me.Visibility != social.VisibilityPrivate || me.KipitidVisibility != social.VisibilityPrivate || me.VisibilityFrom != "link" {
		t.Errorf("linked as %+v", me)
	}
}

// A visibility kept at a link only narrows. Dee shows to her friends here and to everyone at kipitid, and
// tagged Bo, who is private, on a hike before linking: it stays her friends' through her (Cy's), and Bo's tag shows
// it to no friend of his (Vi). When she narrows to private at kipitid later, her friends lose it too.
func TestAPIKipitidKeptHikesOnlyNarrow(t *testing.T) {
	a, k := connected(t)
	ctx := context.Background()
	boAt, cyAt, viAt := person(k, "Bo"), person(k, "Cy"), person(k, "Vi")
	boAt.Visibility = social.VisibilityPrivate
	k.SetUser(boAt)
	deeAt := person(k, "Dee")
	deeAt.Visibility = social.VisibilityPublic
	k.SetUser(deeAt)
	for _, f := range [][2]string{{boAt.Subject, viAt.Subject}, {cyAt.Subject, deeAt.Subject}} {
		if err := k.Befriend(f[0], f[1], true); err != nil {
			t.Fatal(err)
		}
	}
	bo, cy, vi := a.join(t, k, boAt), a.join(t, k, cyAt), a.join(t, k, viAt)

	dee := a.signUp(t)
	// As picked before 2.7.0, which didn't keep whose choice it was.
	if err := a.db.Exec("UPDATE users SET visibility = 'friends' WHERE id = ?", dee.id).Error; err != nil {
		t.Fatal(err)
	}
	friends := postgres.NewFriendshipRepository(a.db)
	if err := friends.CreateFriendship(ctx, social.Friendship{RequesterID: dee.id, AddresseeID: bo.id, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := friends.AcceptFriendship(ctx, dee.id, bo.id, time.Now()); err != nil {
		t.Fatal(err)
	}
	old := dee.upload("track.gpx", "")
	dee.do(http.MethodPut, "/api/hikes/"+old.ID+"/participants/"+bo.id, nil, nil, http.StatusNoContent)
	a.sync(t)
	k.SignIn(&clienttest.User{Subject: deeAt.Subject, Email: dee.email, Name: "Dee"})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("Dee landed on %s", at)
	}
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, http.StatusOK)

	hike := "/api/hikes/" + old.ID
	for _, c := range []*client{vi, a.visitor(t)} {
		c.do(http.MethodGet, hike, nil, nil, http.StatusNotFound)
	}
	vi.do(http.MethodPut, hike+"/kudos", nil, nil, http.StatusNotFound)
	cy.do(http.MethodGet, hike, nil, nil, http.StatusOK)
	cy.do(http.MethodPut, hike+"/kudos", nil, nil, http.StatusNoContent)
	if list, tracks, feed := seesHikes(cy, dee.id); !slices.Equal(list, []string{old.ID}) ||
		!slices.Equal(tracks, []string{old.ID}) || !slices.Equal(feed, []string{old.ID}) {
		t.Errorf("Cy sees %v, %v, %v; want %s", list, tracks, feed, old.ID)
	}

	deeAt.Visibility = social.VisibilityPrivate
	k.SetUser(deeAt)
	a.sync(t)
	for _, path := range []string{hike, hike + "/gpx", hike + "/comments", "/api/users/" + dee.id + "/hikes"} {
		cy.do(http.MethodGet, path, nil, nil, http.StatusNotFound)
	}
	cy.do(http.MethodDelete, hike+"/kudos", nil, nil, http.StatusNotFound)
	var page struct{ Hikes []hikeJSON }
	if cy.do(http.MethodGet, "/api/feed", nil, &page, http.StatusOK); len(page.Hikes) != 0 {
		t.Errorf("Cy's feed: %+v", page.Hikes)
	}
}
