//go:build integration

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

const password = "correct horse battery"

// signUp registers, follows the link emailed, which makes the account and signs it in.
func (a *testApp) signUp(t *testing.T) *client {
	t.Helper()
	c := a.visitor(t)
	c.email = uuid.NewString() + "@test.local"
	// Straight in the database: a failed test may have changed the password.
	t.Cleanup(func() { a.db.Delete(&postgres.UserModel{}, "email = ?", c.email) })
	c.do(http.MethodPost, "/api/auth/register", map[string]string{"email": c.email, "name": "Hiker", "password": password}, nil, http.StatusAccepted)
	// No account until the link is followed.
	if code := c.errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": c.email, "password": password}, http.StatusUnauthorized); code != accounts.CodeInvalidCredentials {
		t.Fatalf("unverified login: code %q", code)
	}
	var me domain.User
	c.do(http.MethodPost, "/api/auth/register/verify", map[string]string{"token": a.token(t, c.email)}, &me, http.StatusCreated)
	if got := c.me(); got.Email != c.email || got.ID != me.ID || got.EmailVerifiedAt == nil {
		t.Fatalf("signed in as %+v, want %q verified", got, c.email)
	}
	c.id = me.ID
	return c
}

type hikeJSON struct {
	ID           string
	Name         string
	DistanceM    float64
	StartedAt    *time.Time
	Planned      bool
	Interactions *struct{ Kudos, Comments int }
}

func (c *client) upload(file, query string) hikeJSON {
	c.t.Helper()
	var out struct {
		Results []struct {
			Hike *hikeJSON
			Code string
		}
	}
	c.do(http.MethodPost, "/api/hikes"+query, gpxForm(c.t, "files", file), &out, http.StatusOK)
	if len(out.Results) != 1 || out.Results[0].Hike == nil {
		c.t.Fatalf("upload %s: %+v", file, out.Results)
	}
	return *out.Results[0].Hike
}

func TestAPIAccountLifecycle(t *testing.T) {
	a := newTestApp(t)
	ana := a.signUp(t)
	if u, _ := url.Parse(a.url); !hasCookie(ana, u, "kipitrek_session") {
		t.Error("no kipitrek_session cookie")
	}

	var me domain.User
	ana.do(http.MethodPatch, "/api/me", map[string]string{"name": "Ana"}, &me, http.StatusOK)
	if me.Name != "Ana" || ana.me().Name != "Ana" {
		t.Errorf("renamed to %q", me.Name)
	}

	// Signed out, the session no longer works; signing in again does.
	ana.do(http.MethodPost, "/api/auth/logout", nil, nil, http.StatusNoContent)
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	if code := ana.errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": "wrong password"}, http.StatusUnauthorized); code != accounts.CodeInvalidCredentials {
		t.Errorf("wrong password: code %q", code)
	}
	ana.do(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, nil, http.StatusOK)

	// Each browser is a session, listed and ended from another.
	other := a.visitor(t)
	other.do(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, nil, http.StatusOK)
	var sessions []accounts.SessionView
	ana.do(http.MethodGet, "/api/me/sessions", nil, &sessions, http.StatusOK)
	if len(sessions) != 2 {
		t.Fatalf("sessions %+v", sessions)
	}
	for _, s := range sessions {
		if !s.Current {
			ana.do(http.MethodDelete, "/api/me/sessions/"+s.ID, nil, nil, http.StatusNoContent)
		}
	}
	other.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)

	// A password reset by email signs out the other devices, and signs in the browser that followed the link.
	other.do(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, nil, http.StatusOK)
	reset := a.visitor(t)
	reset.email, reset.id = ana.email, ana.id
	reset.do(http.MethodPost, "/api/auth/password/forgot", map[string]string{"email": ana.email}, nil, http.StatusNoContent)
	const newPassword = "another horse battery"
	reset.do(http.MethodPost, "/api/auth/password/reset", map[string]string{"token": a.token(t, ana.email), "password": newPassword}, nil, http.StatusOK)
	for _, c := range []*client{ana, other} {
		c.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	}
	ana = reset
	ana.do(http.MethodPut, "/api/me/password", map[string]string{"currentPassword": newPassword, "password": password}, nil, http.StatusNoContent)

	// Five wrong passwords since the last sign-in or password change lock the email on this network, the right one
	// too, until the window passes.
	locked := a.visitor(t)
	for range 5 {
		locked.errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": "wrong password"}, http.StatusUnauthorized)
	}
	if code := locked.errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, http.StatusTooManyRequests); code != accounts.CodeAccountLocked {
		t.Errorf("locked: code %q", code)
	}

	// Deleting the account takes the hikes with it and closes sign-in.
	h := ana.upload("track.gpx", "")
	ana.do(http.MethodDelete, "/api/me", map[string]string{"password": password}, nil, http.StatusNoContent)
	a.visitor(t).do(http.MethodGet, "/api/hikes/"+h.ID, nil, nil, http.StatusNotFound)
	if _, err := postgres.NewAccounts(a.db).GetUserByEmail(context.Background(), ana.email); err == nil {
		t.Error("the account is still there")
	}
}

// A new address takes over once the link mailed to it is opened in the account that asked, not before; the old one is told.
func TestAPIChangeEmail(t *testing.T) {
	a := newTestApp(t)
	ana, bo := a.signUp(t), a.signUp(t)
	const change, confirm = "/api/me/email", "/api/me/email/confirm"
	to := func(email, password string) map[string]string {
		return map[string]string{"email": email, "password": password}
	}
	signIn := func(email string, status int) {
		t.Helper()
		a.visitor(t).do(http.MethodPost, "/api/auth/login", to(email, password), nil, status)
	}
	next := "new-" + ana.email

	ana.do(http.MethodPut, change, to(next, "wrong password"), nil, http.StatusBadRequest)
	if code := ana.errorCode(http.MethodPut, change, to(bo.email, password), http.StatusConflict); code != accounts.CodeEmailTaken {
		t.Errorf("another account's email: code %q", code)
	}
	ana.do(http.MethodPut, change, to(next, password), nil, http.StatusAccepted)
	token := map[string]string{"token": a.token(t, next)}
	signIn(next, http.StatusUnauthorized)
	signIn(ana.email, http.StatusOK)
	if code := bo.errorCode(http.MethodPost, confirm, token, http.StatusBadRequest); code != accounts.CodeInvalidEmailChange {
		t.Errorf("the link in another account: code %q", code)
	}

	ana.do(http.MethodPost, confirm, token, nil, http.StatusOK)
	if me := ana.me(); me.Email != next || me.ID != ana.id || me.EmailVerifiedAt == nil {
		t.Errorf("changed to %q, verified %v", me.Email, me.EmailVerifiedAt)
	}
	signIn(ana.email, http.StatusUnauthorized)
	signIn(next, http.StatusOK)
	a.app.accounts.Wait()
	a.mail.mu.Lock()
	defer a.mail.mu.Unlock()
	if told := a.mail.last[ana.email]; !strings.Contains(told, next) {
		t.Errorf("the old address got %q", told)
	}
}

// hasCookie is whether c holds the cookie name for u.
func hasCookie(c *client, u *url.URL, name string) bool {
	for _, k := range c.http.Jar.Cookies(u) {
		if k.Name == name {
			return true
		}
	}
	return false
}

func TestAPIHikes(t *testing.T) {
	a := newTestApp(t)
	ana := a.signUp(t)

	h := ana.upload("track.gpx", "")
	if h.Name != "Col de la Croix" || h.DistanceM <= 0 || h.StartedAt == nil || h.Planned {
		t.Fatalf("imported %+v", h)
	}
	var list []hikeJSON
	ana.do(http.MethodGet, "/api/hikes", nil, &list, http.StatusOK)
	if len(list) != 1 || list[0].ID != h.ID {
		t.Fatalf("list %+v", list)
	}
	ana.do(http.MethodGet, "/api/hikes/"+h.ID+"/profile", nil, nil, http.StatusOK)
	if gpx := ana.do(http.MethodGet, "/api/hikes/"+h.ID+"/gpx", nil, nil, http.StatusOK); !bytes.Contains(gpx, []byte("<trkpt")) {
		t.Errorf("downloaded GPX %s", gpx)
	}
	ana.do(http.MethodPatch, "/api/hikes/"+h.ID, map[string]any{"name": "Croix", "labels": []string{"alps"}}, nil, http.StatusOK)
	var labels []string
	ana.do(http.MethodGet, "/api/labels", nil, &labels, http.StatusOK)
	if len(labels) != 1 || labels[0] != "alps" {
		t.Errorf("labels %v", labels)
	}

	// A planned route keeps no times until it is walked.
	plan := ana.upload("route.gpx", "?planned=true")
	if !plan.Planned || plan.StartedAt != nil {
		t.Fatalf("planned %+v", plan)
	}
	var done hikeJSON
	ana.do(http.MethodPost, "/api/hikes/"+plan.ID+"/done", gpxForm(t, "file", "track.gpx"), &done, http.StatusOK)
	if done.Planned || done.StartedAt == nil {
		t.Errorf("marked done %+v", done)
	}

	// The same with the file of a watch, kept as GPX.
	watch := ana.upload("watch.fit", "?planned=true")
	if !watch.Planned || watch.StartedAt != nil {
		t.Fatalf("planned from FIT %+v", watch)
	}
	ana.do(http.MethodPost, "/api/hikes/"+watch.ID+"/done", gpxForm(t, "file", "watch.fit"), &done, http.StatusOK)
	if gpx := ana.do(http.MethodGet, "/api/hikes/"+watch.ID+"/gpx", nil, nil, http.StatusOK); done.StartedAt == nil || !bytes.Contains(gpx, []byte("<gpxtpx:hr>")) {
		t.Errorf("marked done with FIT %+v", done)
	}

	var bad struct{ Results []struct{ Code string } }
	ana.do(http.MethodPost, "/api/hikes", gpxForm(t, "files", "invalid.gpx"), &bad, http.StatusOK)
	if len(bad.Results) != 1 || bad.Results[0].Code != "invalid_gpx" {
		t.Errorf("invalid upload %+v", bad.Results)
	}

	raw := ana.do(http.MethodGet, "/api/hikes/export", nil, nil, http.StatusOK)
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("export: %v, %d files", err, len(zr.File))
	}

	var deleted struct{ Deleted int }
	ana.do(http.MethodPost, "/api/hikes/delete", map[string]any{"ids": []string{h.ID, plan.ID, watch.ID}}, &deleted, http.StatusOK)
	if deleted.Deleted != 3 {
		t.Errorf("deleted %d", deleted.Deleted)
	}
	ana.do(http.MethodGet, "/api/hikes", nil, &list, http.StatusOK)
	if len(list) != 0 {
		t.Errorf("left %+v", list)
	}
}

// Who sees a hike follows its owner's visibility and friendships.
// dayLong is what the app's recorder sends after 12 hours at a point a second, the most a GPS gives.
func dayLong() []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1" creator="kipitrek" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>Hike</name><trkseg>`)
	start := time.Date(2026, 7, 1, 6, 0, 0, 0, time.UTC)
	for i := range 12 * 3600 {
		fmt.Fprintf(&b, `<trkpt lat="%.7f" lon="6.8000000"><ele>%d.0</ele><time>%s</time></trkpt>`,
			45+float64(i)*3e-5, 1000+i%600, start.Add(time.Duration(i)*time.Second).Format("2006-01-02T15:04:05.000Z"))
	}
	b.WriteString("</trkseg></trk></gpx>\n")
	return b.Bytes()
}

func TestAPIRecordedDay(t *testing.T) {
	ana := newTestApp(t, func(c *config.Config) { c.MaxUploadMB = 20 }).signUp(t) // the default
	day := dayLong()
	kept := func(h hikeJSON) {
		t.Helper()
		if h.Planned || h.StartedAt == nil || h.DistanceM < 143_000 || h.DistanceM > 145_000 {
			t.Errorf("recorded day %+v", h)
		}
		if gpx := ana.do(http.MethodGet, "/api/hikes/"+h.ID+"/gpx", nil, nil, http.StatusOK); bytes.Count(gpx, []byte("<trkpt")) != 12*3600 {
			t.Errorf("%d points kept", bytes.Count(gpx, []byte("<trkpt")))
		}
	}

	var out struct {
		Results []struct {
			Hike *hikeJSON
			Code string
		}
	}
	ana.do(http.MethodPost, "/api/hikes?force=true", fileForm("files", "recording.gpx", day), &out, http.StatusOK)
	if len(out.Results) != 1 || out.Results[0].Hike == nil {
		t.Fatalf("saved %+v", out.Results)
	}
	kept(*out.Results[0].Hike)

	// Following a planned route, it completes that one.
	plan := ana.upload("route.gpx", "?planned=true")
	var done hikeJSON
	ana.do(http.MethodPost, "/api/hikes/"+plan.ID+"/done", fileForm("file", "recording.gpx", day), &done, http.StatusOK)
	kept(done)
}

func TestAPIVisibilityAndFriends(t *testing.T) {
	a := newTestApp(t)
	ana, bo := a.signUp(t), a.signUp(t)
	anon := a.visitor(t)
	h := ana.upload("track.gpx", "")
	path := "/api/hikes/" + h.ID

	sees := func(who *client, want bool) {
		t.Helper()
		status := http.StatusNotFound
		if want {
			status = http.StatusOK
		}
		who.do(http.MethodGet, path, nil, nil, status)
	}
	sees(ana, true)
	sees(bo, false)
	sees(anon, false)

	ana.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "public"}, nil, http.StatusOK)
	sees(bo, true)
	sees(anon, true)

	ana.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "friends"}, nil, http.StatusOK)
	sees(bo, false)
	sees(anon, false)

	// A request alone shows nothing; once accepted, friends see the hike.
	var rel struct{ Relation string }
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, &rel, http.StatusOK)
	sees(bo, false)
	ana.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, &rel, http.StatusOK)
	if rel.Relation != "friends" {
		t.Fatalf("relation %q", rel.Relation)
	}
	sees(bo, true)
	sees(anon, false)

	// The shared profile, and since when they hike here, kipitrek's own.
	var profile struct {
		User     struct{ ID string }
		Relation string
		CanView  bool
	}
	bo.do(http.MethodGet, "/api/social/people/"+ana.id, nil, &profile, http.StatusOK)
	if profile.User.ID != ana.id || profile.Relation != "friends" || !profile.CanView {
		t.Errorf("profile %+v", profile)
	}
	var card struct{ ID, CreatedAt string }
	bo.do(http.MethodGet, "/api/users/"+ana.id, nil, &card, http.StatusOK)
	if card.ID != ana.id || card.CreatedAt == "" {
		t.Errorf("user card %+v", card)
	}
	anon.do(http.MethodGet, "/api/social/people/"+ana.id, nil, nil, http.StatusNotFound)
	anon.do(http.MethodGet, "/api/users/"+ana.id, nil, nil, http.StatusNotFound)
	var conns struct{ Friends []struct{ ID string } }
	ana.do(http.MethodGet, "/api/social/connections", nil, &conns, http.StatusOK)
	if len(conns.Friends) != 1 || conns.Friends[0].ID != bo.id {
		t.Errorf("connections %+v", conns)
	}

	// Friends interact; only the owner edits.
	bo.do(http.MethodPut, path+"/kudos", nil, nil, http.StatusNoContent)
	bo.do(http.MethodPost, path+"/comments", map[string]string{"body": "nice one"}, nil, http.StatusCreated)
	bo.do(http.MethodPost, path+"/comments", map[string]string{"body": strings.Repeat("a", 1001)}, nil, http.StatusBadRequest)
	var got hikeJSON
	ana.do(http.MethodGet, path, nil, &got, http.StatusOK)
	if got.Interactions == nil || got.Interactions.Kudos != 1 || got.Interactions.Comments != 1 {
		t.Errorf("interactions %+v", got.Interactions)
	}
	bo.do(http.MethodPatch, path, map[string]string{"name": "mine now"}, nil, http.StatusNotFound)
	bo.do(http.MethodDelete, path, nil, nil, http.StatusNotFound)

	var feed struct{ Hikes []hikeJSON }
	bo.do(http.MethodGet, "/api/feed", nil, &feed, http.StatusOK)
	if len(feed.Hikes) != 1 || feed.Hikes[0].ID != h.ID {
		t.Errorf("feed %+v", feed.Hikes)
	}

	// A hike kept to its people is nobody else's, even through someone tagged on it who shows to everyone.
	cy := a.signUp(t)
	bo.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "public"}, nil, http.StatusOK)
	cy.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, nil, http.StatusOK)
	ana.do(http.MethodPut, "/api/social/friends/"+cy.id, nil, nil, http.StatusOK)
	ana.do(http.MethodPut, path+"/participants/"+bo.id, nil, nil, http.StatusNoContent)
	sees(anon, true)
	setOwn := func(v string) {
		t.Helper()
		var set struct{ Visibility *string }
		ana.do(http.MethodPatch, path, map[string]string{"visibility": v}, &set, http.StatusOK)
		if set.Visibility == nil || *set.Visibility != v {
			t.Errorf("set %q, answered %v", v, set.Visibility)
		}
	}
	lists := func(who *client, owner string, feed bool) (n int) {
		t.Helper()
		var list []hikeJSON
		who.do(http.MethodGet, "/api/users/"+owner+"/hikes", nil, &list, http.StatusOK)
		var tracks struct{ Features []any }
		who.do(http.MethodGet, "/api/users/"+owner+"/hikes/tracks", nil, &tracks, http.StatusOK)
		n = len(list) + len(tracks.Features)
		if feed {
			var page struct{ Hikes []hikeJSON }
			who.do(http.MethodGet, "/api/feed", nil, &page, http.StatusOK)
			n += len(page.Hikes)
		}
		return n
	}
	if n := lists(cy, ana.id, true) + lists(anon, bo.id, false); n != 5 {
		t.Errorf("listed %d times before, want 5", n)
	}
	setOwn("private")
	for _, who := range []*client{cy, anon} {
		for _, sub := range []string{"", "/profile", "/gpx", "/card.png", "/summits", "/comments"} {
			who.do(http.MethodGet, path+sub, nil, nil, http.StatusNotFound)
		}
	}
	cy.do(http.MethodPut, path+"/kudos", nil, nil, http.StatusNotFound)
	if n := lists(cy, ana.id, true) + lists(cy, bo.id, false) + lists(anon, bo.id, false); n != 0 {
		t.Errorf("a private hike is listed %d times", n)
	}
	sees(ana, true)
	sees(bo, true)
	setOwn("friends")
	sees(cy, true)
	sees(anon, false)
	// Only its owner sets it, or is told what it is.
	for _, who := range []*client{bo, cy} {
		who.do(http.MethodPatch, path, map[string]string{"visibility": ""}, nil, http.StatusNotFound)
		var seen struct{ Visibility *string }
		who.do(http.MethodGet, path, nil, &seen, http.StatusOK)
		if seen.Visibility != nil {
			t.Errorf("someone else is told the hike's visibility: %q", *seen.Visibility)
		}
	}
	anon.do(http.MethodPatch, path, map[string]string{"visibility": ""}, nil, http.StatusUnauthorized)
	ana.do(http.MethodPatch, path, map[string]string{"visibility": "everyone"}, nil, http.StatusBadRequest)
	setOwn("")
	sees(anon, true)

	bo.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "private"}, nil, http.StatusOK)
	ana.do(http.MethodDelete, path+"/participants/"+bo.id, nil, nil, http.StatusNoContent)
	bo.do(http.MethodDelete, "/api/social/friends/"+ana.id, nil, nil, http.StatusNoContent)
	sees(bo, false)
	bo.do(http.MethodDelete, "/api/social/friends/"+ana.id, nil, nil, http.StatusNotFound)
}
