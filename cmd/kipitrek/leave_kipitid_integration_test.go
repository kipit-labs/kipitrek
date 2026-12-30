//go:build integration

package main

// Leaving kipitid: kipitrek keeps its people, hikes and friends, runs without kipitid, and knows everyone again when it
// connects to it later. Nobody sees a hike they didn't see before, on the way out or back.

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// rows is every row of every table of db, each as JSON, sorted.
func rows(t *testing.T, db *gorm.DB) map[string][]string {
	t.Helper()
	var tables []string
	if err := db.Raw(`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		AND table_name <> 'spatial_ref_sys'`).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{}
	for _, name := range tables {
		var rs []string
		if err := db.Raw(`SELECT to_jsonb(t)::text FROM "` + name + `" t`).Scan(&rs).Error; err != nil {
			t.Fatal(err)
		}
		slices.Sort(rs)
		all[name] = rs
	}
	return all
}

// differ are the tables whose rows aren't the same in a and b.
func differ(a, b map[string][]string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(a)) {
		if !slices.Equal(a[name], b[name]) {
			out = append(out, name)
		}
	}
	return out
}

// edited is rs with each match of the pattern replaced, sorted.
func edited(rs []string, pattern, by string) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = regexp.MustCompile(pattern).ReplaceAllString(r, by)
	}
	slices.Sort(out)
	return out
}

// leaving is a world kipitrek was used in for a while: its own admin, Root, and Fay from before kipitid, Fay linked
// since; Ana, kipitid's admin, Bo and Oz, its other admin, who signed in from kipitid; Cy, Di and Gil, who never did; Eve,
// banned there. They hike, tag each other, are friends, and cheer each other on.
type leaving struct {
	t   *testing.T
	db  *gorm.DB
	app *testApp
	k   *clienttest.Kipitid
	ids map[string]string // by name
	// hikes by whose they are; Fay's "fay before" is from before she linked.
	hikes map[string]string
}

func sub(name string) string { return "sub-" + name }

func mail(name string) string { return name + "@trek.test" }

func (l *leaving) profile(name string, v social.Visibility) {
	l.k.SetUser(kipitid.User{Subject: sub(name), Name: name, Visibility: v, Banned: name == "eve" && l.ids != nil})
}

// at signs name in from kipitid, in a new browser.
func (l *leaving) at(name string, admin bool) *client {
	l.t.Helper()
	u := &clienttest.User{Subject: sub(name), Email: mail(name), Name: name, AuthTime: time.Now().Add(time.Second)}
	if admin {
		u.Groups, u.AMR = []string{"kipitrek:admin"}, []string{"pwd", "mfa"}
	}
	l.k.SignIn(u)
	b := l.app.browser(l.t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/" {
		l.t.Fatalf("%s landed on %s", name, at)
	}
	b.id = b.me().ID
	return b
}

// link signs name in at kipitid, where kipitrek asks for the password of their account, and links it. secret passes
// the second factor of an account with one.
func (l *leaving) link(name, secret string) *client {
	l.t.Helper()
	l.k.SignIn(&clienttest.User{Subject: sub(name), Email: mail(name), Name: name, AuthTime: time.Now().Add(time.Second)})
	b := l.app.browser(l.t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		l.t.Fatalf("%s landed on %s", name, at)
	}
	want := http.StatusOK
	if secret != "" {
		want = http.StatusAccepted
	}
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, want)
	if secret != "" {
		// The step after now's: a code is good once, and the set-up used now's.
		b.do(http.MethodPost, "/api/auth/mfa", map[string]string{"code": accounts.TOTPCode(secret, time.Now().Add(30*time.Second))}, nil, http.StatusOK)
	}
	b.id = b.me().ID
	return b
}

// setUp is a new database with its admin, Root, so that people can sign up.
func setUp(t *testing.T) *gorm.DB {
	t.Helper()
	ctx, db := t.Context(), tempDB(t)
	if err := postgres.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := postgres.NewAccounts(db).CreateUser(ctx, domain.User{Account: accounts.Account{Email: mail("root"), Name: "root",
		PasswordHash: "x", Groups: []string{accounts.GroupAdmin}}}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newLeaving(t *testing.T) *leaving {
	t.Helper()
	db := setUp(t)
	l := &leaving{t: t, db: db, app: serve(t, db), k: clienttest.NewKipitid(t, "kipitrek", oidcSecret), hikes: map[string]string{}}
	fay := l.app.signUp(t)
	if err := db.Exec("UPDATE users SET email = ?, name = 'fay' WHERE id = ?", mail("fay"), fay.id).Error; err != nil {
		t.Fatal(err)
	}
	l.hikes["fay before"] = fay.upload("track.gpx", "").ID

	l.connect()
	people := map[string]social.Visibility{"ana": social.VisibilityFriends, "bo": social.VisibilityPublic, "oz": social.VisibilityFriends,
		"cy": social.VisibilityFriends, "di": social.VisibilityFriends, "gil": social.VisibilityFriends, "eve": social.VisibilityFriends, "fay": social.VisibilityPublic}
	for name, v := range people {
		l.profile(name, v)
	}
	l.app.sync(t)
	ana, bo, eve, oz := l.at("ana", true), l.at("bo", false), l.at("eve", false), l.at("oz", true)
	fay = l.link("fay", "") // private on kipitrek: she shows to everyone from here on, but for that hike
	fay.do(http.MethodPatch, "/api/me", map[string]string{"visibility": "public"}, nil, http.StatusOK)
	fay.do(http.MethodPatch, "/api/hikes/"+l.hikes["fay before"], map[string]string{"visibility": "private"}, nil, http.StatusOK)
	for _, f := range []struct {
		from, to string
		accepted bool
	}{{"ana", "bo", true}, {"cy", "ana", true}, {"di", "ana", false}, {"eve", "bo", true}, {"fay", "cy", true}, {"gil", "ana", true}} {
		if err := l.k.Befriend(sub(f.from), sub(f.to), f.accepted); err != nil {
			t.Fatal(err)
		}
	}
	l.app.sync(t)
	l.hikes["ana"] = ana.upload("track.gpx", "").ID
	for name, c := range map[string]*client{"bo": bo, "eve": eve, "oz": oz, "fay": fay} {
		l.hikes[name] = c.upload("garmin_ext.gpx", "").ID
	}
	l.ids = map[string]string{}
	for name := range people {
		l.ids[name] = l.app.userID(t, l.k, kipitid.User{Subject: sub(name)})
	}
	hike := "/api/hikes/" + l.hikes["ana"]
	for _, name := range []string{"cy", "gil"} {
		ana.do(http.MethodPut, hike+"/participants/"+l.ids[name], nil, nil, http.StatusNoContent)
	}
	bo.do(http.MethodPut, hike+"/kudos", nil, nil, http.StatusNoContent)
	bo.do(http.MethodPost, hike+"/comments", map[string]string{"body": "What a view!"}, nil, http.StatusCreated)
	l.profile("eve", social.VisibilityFriends) // banned from now on
	l.app.sync(t)
	return l
}

func (l *leaving) connect() {
	l.t.Helper()
	l.app = serve(l.t, l.db, withOIDC(l.k.Provider, false))
	l.k.PokeURL = l.app.url + kipitid.PokePath
}

// leave is the command, with kipitid's address in the settings.
func (l *leaving) leave(email, issuer string) (string, error) {
	var out bytes.Buffer
	err := leaveKipitid(l.t.Context(), &config.Config{AppURL: appURL, OIDCIssuer: issuer}, l.db, email, &out)
	return out.String(), err
}

// seen is who sees which hike, "viewer>hike", for everyone and a visitor.
func (l *leaving) seen() map[string]bool {
	l.t.Helper()
	viewers := map[string]uuid.UUID{"visitor": uuid.Nil}
	for name, id := range l.ids {
		viewers[name] = uuid.MustParse(id)
	}
	out := map[string]bool{}
	for viewer, id := range viewers {
		for hike, h := range l.hikes {
			_, err := l.app.app.hikes.Get(context.Background(), id, uuid.MustParse(h))
			if err == nil {
				out[viewer+">"+hike] = true
			} else if !errors.Is(err, domain.ErrNotFound) {
				l.t.Fatal(err)
			}
		}
	}
	return out
}

// choose opens link (or what the command printed) and sets the password, with an email for someone who has none.
func (l *leaving) choose(link, email string) *client {
	l.t.Helper()
	m := regexp.MustCompile(`/reset-password#(\S+)`).FindStringSubmatch(link)
	if m == nil {
		l.t.Fatalf("no link in %q", link)
	}
	q, err := url.ParseQuery(m[1])
	if err != nil || (q.Get("email") == "1") != (email != "") {
		l.t.Fatalf("the link %q, for %q: %v", link, email, err)
	}
	c := l.app.visitor(l.t)
	c.do(http.MethodPost, "/api/auth/password/reset", map[string]string{"token": q.Get("token"), "password": password, "email": email}, nil, http.StatusOK)
	c.id = c.me().ID
	return c
}

// A leave refused or interrupted changes nothing, in any table.
func TestAPILeaveKipitidAllOrNothing(t *testing.T) {
	l := newLeaving(t)
	before := rows(t, l.db)
	for what, c := range map[string][2]string{
		"no one's email":            {mail("nobody"), l.k.URL},
		"not an email":              {"ana", l.k.URL},
		"someone banned at kipitid": {mail("eve"), l.k.URL},
		"another kipitid's address": {mail("ana"), "https://id.example.com"},
		"no address":                {mail("ana"), ""},
	} {
		if out, err := l.leave(c[0], c[1]); err == nil || out != "" {
			t.Errorf("%s: left, %q", what, out)
		}
	}
	// Its last write fails, all the others done.
	for _, q := range []string{
		`CREATE FUNCTION stop() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stopped'; END $$`,
		`CREATE TRIGGER stop BEFORE UPDATE OF issuer ON identities FOR EACH ROW EXECUTE FUNCTION stop()`,
	} {
		if err := l.db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if out, err := l.leave(mail("ana"), l.k.URL); err == nil || !strings.Contains(err.Error(), "stopped") || out != "" {
		t.Errorf("interrupted: %q, %v", out, err)
	}
	if ts := differ(before, rows(t, l.db)); len(ts) != 0 {
		t.Errorf("a leave that failed changed %v", ts)
	}
	l.app.sync(t) // still connected
	if err := stillOnKipitid(t.Context(), l.db); err == nil || !strings.Contains(err.Error(), "leave-kipitid") {
		t.Errorf("starting without kipitid, not left: %v", err)
	}
}

func TestAPILeaveKipitid(t *testing.T) {
	l := newLeaving(t)
	before, saw := rows(t, l.db), l.seen()
	for _, s := range []string{"bo>ana", "cy>ana", "visitor>bo", "visitor>fay", "ana>eve", "fay>fay before"} {
		if want := s != "ana>eve"; saw[s] != want {
			t.Fatalf("%s seen: %v; %v", s, saw[s], saw)
		}
	}
	out, err := l.leave(mail("ana"), l.k.URL)
	if err != nil {
		t.Fatal(err)
	}
	after := rows(t, l.db)

	// Hikes, tags, friendships, kudos and the rest: every row the same, but for how people sign in and what is kipitid's.
	if ts := differ(before, after); !slices.Equal(ts, []string{"audit_events", "identities", "kipitid_cursors", "password_resets", "sessions", "user_groups", "users"}) {
		t.Errorf("leaving changed %v", ts)
	}
	for _, name := range []string{"hikes", "hike_participants", "friendships", "hike_kudos", "hike_comments"} {
		if len(after[name]) == 0 {
			t.Errorf("no %s to keep", name)
		}
	}
	if got := edited(after["identities"], `"left:`, `"`); !slices.Equal(got, before["identities"]) {
		t.Errorf("identities = %v\nwere %v", got, before["identities"])
	}
	const signIn = `"(banned_at|kipitid_banned|kipitid_visibility|link_visibility|import_owed_at|avatar_id)": [^,}]*`
	if got, was := edited(after["users"], signIn, ""), edited(before["users"], signIn, ""); !slices.Equal(got, was) {
		t.Errorf("users = %v\nwere %v", got, was)
	}
	if n := len(after["audit_events"]) - len(before["audit_events"]); n != 2 {
		t.Errorf("%d events in the audit log, want the leave and the link", n)
	}
	if got := l.seen(); !maps.Equal(got, saw) {
		t.Errorf("after leaving, seen %v\nwas %v", got, saw)
	}

	// A server still running brings no one back, and signs no one in at kipitid.
	l.k.SetUser(kipitid.User{Subject: "sub-new", Name: "new", Visibility: social.VisibilityFriends})
	if err := l.app.puller.Sync(t.Context()); !errors.Is(err, accounts.ErrLeftKipitid) {
		t.Errorf("synced after leaving: %v", err)
	}
	l.k.SignIn(&clienttest.User{Subject: sub("bo"), Email: mail("bo")})
	b := l.app.browser(t)
	b.visit(kipitid.StartPath)
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	if ts := differ(after, rows(t, l.db)); len(ts) > 1 || len(ts) == 1 && ts[0] != "audit_events" {
		t.Errorf("a server still running changed %v", ts)
	}

	if err := stillOnKipitid(t.Context(), l.db); err != nil {
		t.Errorf("left, not starting without kipitid: %v", err)
	}
	l.app = serve(t, l.db)
	l.back(l.withoutKipitid(out))
}

// withoutKipitid lets the admin, then members, back in to the accounts they had. It returns the key of Ana's
// authenticator app.
func (l *leaving) withoutKipitid(out string) string {
	t := l.t
	ana := l.choose(out, "")
	if ana.id != l.ids["ana"] {
		t.Fatalf("ana is %+v", ana.me())
	}
	var totp accounts.TOTPSetup
	ana.do(http.MethodPost, "/api/me/totp", map[string]string{"password": password}, &totp, http.StatusOK)
	ana.do(http.MethodPut, "/api/me/totp", map[string]string{"code": accounts.TOTPCode(totp.Secret, time.Now())}, nil, http.StatusOK)
	var people []struct {
		ID, Name, Email string
		Pending         bool
		BannedAt        *time.Time
		Groups          []string
	}
	ana.do(http.MethodGet, "/api/admin/users", nil, &people, http.StatusOK)
	var pending []string
	for _, p := range people {
		if p.Pending {
			pending = append(pending, p.Name)
		}
		if (p.BannedAt != nil) != (p.Name == "eve") || slices.Contains(p.Groups, "admin") != (p.Name == "ana" || p.Name == "root") {
			t.Errorf("%+v", p)
		}
	}
	slices.Sort(pending)
	if len(people) != 9 || !slices.Equal(pending, []string{"bo", "cy", "di", "eve", "fay", "gil", "oz"}) {
		t.Fatalf("%d people, pending %v", len(people), pending)
	}
	passwordLink := func(name string) string {
		var link struct{ Link string }
		ana.do(http.MethodPost, "/api/admin/users/"+l.ids[name]+"/password-link", map[string]string{}, &link, http.StatusOK)
		if link.Link == "" { // emailed, to who has an address
			l.app.app.accounts.Wait()
			l.app.mail.mu.Lock()
			defer l.app.mail.mu.Unlock()
			return l.app.mail.last[mail(name)]
		}
		return link.Link
	}
	bo := l.choose(passwordLink("bo"), "")
	if bo.id != l.ids["bo"] || len(bo.connections().Friends) != 2 {
		t.Errorf("bo is %+v, with %+v", bo.me(), bo.connections())
	}
	bo.do(http.MethodGet, "/api/hikes/"+l.hikes["ana"], nil, nil, http.StatusOK)
	// His profile is his own now: he hides, and hikes.
	bo.do(http.MethodPatch, "/api/me", map[string]string{"name": "Bobby", "visibility": "private"}, nil, http.StatusOK)
	l.hikes["bo away"] = bo.upload("watch.fit", "").ID
	cy := l.choose(passwordLink("cy"), mail("cy"))
	if cy.id != l.ids["cy"] || cy.me().Email != mail("cy") || len(cy.connections().Friends) != 2 {
		t.Errorf("cy is %+v, with %+v", cy.me(), cy.connections())
	}
	l.hikes["cy away"] = cy.upload("garmin_ext.gpx", "").ID
	if code := ana.errorCode(http.MethodPost, "/api/admin/users/"+l.ids["eve"]+"/password-link", map[string]string{}, http.StatusConflict); code != accounts.CodeBannedUser {
		t.Errorf("a link for someone banned: %q", code)
	}
	// Friends are kipitrek's own now.
	ana.do(http.MethodPut, "/api/social/friends/"+l.ids["di"], nil, nil, http.StatusOK)
	bo.do(http.MethodPut, "/api/social/friends/"+l.ids["cy"], nil, nil, http.StatusOK)

	// Run again with kipitid out of the settings, the command gives a new link.
	if again, err := l.leave(mail("ana"), ""); err != nil || !strings.Contains(again, "#token=") {
		t.Errorf("run again: %q, %v", again, err)
	}
	ana.do(http.MethodGet, "/api/admin/users", nil, nil, http.StatusOK)
	return totp.Secret
}

// back connects kipitrek to the kipitid it left: the same people, each once, and no hike shown to anyone new, though
// everyone there shows to everybody since.
func (l *leaving) back(secret string) {
	t := l.t
	saw := l.seen()
	for name := range l.ids {
		l.profile(name, social.VisibilityPublic)
	}
	same := func(when string) {
		t.Helper()
		if got := l.seen(); !maps.Equal(got, saw) {
			t.Errorf("%s, seen %v\nwas %v", when, got, saw)
		}
	}
	l.connect()
	l.app.sync(t)
	same("back at kipitid")
	oz, fay := l.at("oz", false), l.at("fay", false)
	if oz.id != l.ids["oz"] || slices.Contains(oz.me().Groups, accounts.GroupAdmin) || fay.id != l.ids["fay"] {
		t.Errorf("oz is %+v, fay %+v", oz.me(), fay.me())
	}
	for name, secret := range map[string]string{"ana": secret, "bo": "", "cy": ""} {
		if c := l.link(name, secret); c.id != l.ids[name] || slices.Contains(c.me().Groups, accounts.GroupAdmin) != (name == "ana") {
			t.Errorf("%s is %+v", name, c.me())
		}
	}
	l.app.sync(t)
	for name, id := range l.ids {
		if got := l.app.userID(t, l.k, kipitid.User{Subject: sub(name)}); got != id {
			t.Errorf("%s is %s, was %s", name, got, id)
		}
	}
	// Root, the eight, and new, who came to kipitid since.
	if us := rows(t, l.db)["users"]; len(us) != 10 {
		t.Errorf("%d people: %v", len(us), us)
	}
	if fs := atKipitid(l.k); len(fs) != 7 {
		t.Errorf("kipitid's friendships, those made since too: %v", fs)
	}
	same("linked again")
	bo, err := postgres.NewAccounts(l.db).GetUser(t.Context(), l.ids["bo"])
	if err != nil || bo.Name != "bo" || bo.Visibility != social.VisibilityPrivate {
		t.Errorf("bo's name isn't kipitid's again, or his hikes show to more: %+v, %v", bo, err)
	}
}

// The command says how it's used.
func TestLeaveCommandUsage(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"--help"}, {"a@b.c", "d@e.f"}} {
		if err := leaveCmd(args); err == nil {
			t.Errorf("%v: done", args)
		}
	}
}
