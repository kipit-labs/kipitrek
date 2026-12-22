//go:build integration

package main

// Signing in with kipitid: the client module against an in-process OpenID Connect provider (clienttest), through
// the real wire() on PostGIS. The client module's own journey runs it against kipitid itself.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/security"
)

const oidcSecret = "trek-secret-0123456789abcdef"

// withOIDC signs people in at idp; localOff turns passwords off.
func withOIDC(idp *clienttest.Provider, localOff bool) func(*config.Config) {
	return func(c *config.Config) {
		c.OIDCIssuer, c.OIDCClientID, c.OIDCClientSecret, c.LocalLoginOff = idp.URL, idp.ClientID, idp.ClientSecret, localOff
	}
}

// browser is a visitor on the app's own URL, where the provider sends it back.
func (a *testApp) browser(t *testing.T) *client {
	c := a.visitor(t)
	c.base = appURL
	return c
}

// visit GETs path (or a URL), following redirects through the provider, and returns where it landed.
func (c *client) visit(u string) *url.URL {
	c.t.Helper()
	if strings.HasPrefix(u, "/") {
		u = c.base + u
	}
	res, err := c.http.Get(u)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.Request.URL
}

// Ana had an account here before kipitid. Her first sign-in there with the same email links nothing by itself: she
// proves the account is hers with its password, once, and from then on signs in at kipitid only, as the same
// account. A wrong password links nothing.
func TestAPIOIDCLink(t *testing.T) {
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	a := newTestApp(t, withOIDC(idp, false))
	ana := a.signUp(t)
	ana.upload("track.gpx", "")

	if st := a.visitor(t).state(); st.OIDC != idp.URL || st.LocalOff || st.Kipitid {
		t.Errorf("state = %+v", st)
	}

	idp.SignIn(&clienttest.User{Subject: "sub-" + ana.email, Email: strings.ToUpper(ana.email), Name: "Ana", Groups: []string{"kipitrek:admin"}})
	b := a.browser(t)
	if at := b.visit(kipitid.StartPath); at.String() != appURL+"/link-account" {
		t.Fatalf("landed on %s", at)
	}
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	var pending struct{ Email string }
	b.do(http.MethodGet, kipitid.LinkPath, nil, &pending, http.StatusOK)
	if !strings.EqualFold(pending.Email, ana.email) {
		t.Errorf("pending = %+v", pending)
	}
	if code := a.browser(t).errorCode(http.MethodGet, kipitid.LinkPath, nil, http.StatusBadRequest); code != accounts.CodeLinkExpired {
		t.Errorf("another browser: %q", code)
	}
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": "not my password"}, http.StatusUnauthorized); code != accounts.CodeInvalidCredentials {
		t.Errorf("wrong password: %q", code)
	}
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, http.StatusOK)
	if st := b.state(); st.User == nil || st.User.ID != ana.id || !st.AtProvider || !st.User.IsAdmin() {
		t.Fatalf("linked as %+v, want %s", st, ana.id)
	}
	b.do(http.MethodGet, "/api/hikes", nil, nil, http.StatusOK)
	b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusBadRequest)
	// Her password session from before ended: whoever else had the password is out.
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)

	// Her password no longer signs in, nor changes: the account is kipitid's now.
	if code := a.visitor(t).errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, http.StatusUnauthorized); code != accounts.CodeInvalidCredentials {
		t.Errorf("password sign-in: %q", code)
	}
	if code := b.errorCode(http.MethodPut, "/api/me/password", map[string]string{"currentPassword": password, "password": "another horse"}, http.StatusForbidden); code != accounts.CodeAtProvider {
		t.Errorf("change password: %q", code)
	}

	// Signing out ends the app's session, then kipitid's.
	var out struct{ Redirect string }
	b.do(http.MethodPost, "/api/auth/logout", nil, &out, http.StatusOK)
	if at := b.visit(out.Redirect); at.String() != appURL+"/" || idp.SignedIn() != nil {
		t.Errorf("signed out to %s, at the provider %+v", at, idp.SignedIn())
	}
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)

	// Her next sign-in at kipitid finds her account at once.
	idp.SignIn(&clienttest.User{Subject: "sub-" + ana.email, Email: ana.email})
	phone := a.browser(t)
	if at := phone.visit(kipitid.StartPath + "?next=/hikes"); at.String() != appURL+"/hikes" {
		t.Fatalf("signed in again, landed on %s", at)
	}
	if me := phone.me(); me.ID != ana.id || me.IsAdmin() {
		t.Errorf("signed in again as %+v", me)
	}

	// An admin makes her no link: it would never work.
	boss := "boss-" + ana.email
	idp.SignIn(&clienttest.User{Subject: "sub-" + boss, Email: boss, Groups: []string{"admin"}, AMR: []string{"pwd", "mfa"}})
	admin := a.browser(t)
	admin.visit(kipitid.StartPath)
	t.Cleanup(func() { a.db.Delete(&postgres.UserModel{}, "email = ?", boss) })
	for _, link := range []string{"password-link", "recovery-link"} {
		if code := admin.errorCode(http.MethodPost, "/api/admin/users/"+ana.id+"/"+link, map[string]string{}, http.StatusForbidden); code != accounts.CodeAtProvider {
			t.Errorf("%s: %q", link, code)
		}
	}
	phone.do(http.MethodDelete, "/api/me", map[string]string{"password": ""}, nil, http.StatusNoContent)
}

// Not linking leaves both accounts alone; guesses at the password count against the account's sign-in lock, the
// same one as its password sign-ins.
func TestAPIOIDCLinkCancelAndLimit(t *testing.T) {
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	a := newTestApp(t, withOIDC(idp, false))
	ana := a.signUp(t) // one wrong sign-in for her account
	idp.SignIn(&clienttest.User{Subject: "sub-" + ana.email, Email: ana.email})

	b := a.browser(t)
	b.visit(kipitid.StartPath)
	b.do(http.MethodDelete, kipitid.LinkPath, nil, nil, http.StatusNoContent)
	b.errorCode(http.MethodGet, kipitid.LinkPath, nil, http.StatusBadRequest)
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)

	b.visit(kipitid.StartPath)
	for range 4 {
		b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": "not my password"}, http.StatusUnauthorized)
	}
	if code := b.errorCode(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, http.StatusTooManyRequests); code != accounts.CodeAccountLocked {
		t.Errorf("over the account's limit: %q", code)
	}
	if code := a.visitor(t).errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": ana.email, "password": password}, http.StatusTooManyRequests); code != accounts.CodeAccountLocked {
		t.Errorf("password sign-in over the limit: %q", code)
	}
}

// With local login off, kipitid is the only way in: no sign-up, passwords, resets or invites (not served: signed out
// they answer as any route needing a session, signed in as none), kipitid's admins are the app's, and an account from
// before still links with its old password.
func TestAPIOIDCOnly(t *testing.T) {
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	a := newTestApp(t, withOIDC(idp, true))
	anon := a.visitor(t)
	if st := anon.state(); !st.LocalOff || st.SetupRequired || st.RegistrationOpen {
		t.Errorf("state = %+v", st)
	}
	hash, _ := security.NewBcryptHasher(0).Hash(password)
	now := time.Now()
	bo, err := postgres.NewAccounts(a.db).CreateUser(context.Background(), domain.User{Account: accounts.Account{
		Email: uuid.NewString() + "@test.local", PasswordHash: hash, EmailVerifiedAt: &now}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Delete(&postgres.UserModel{}, "id = ?", bo.ID) })
	local := map[string]map[string]string{
		"/api/auth/register":        {"email": uuid.NewString() + "@test.local", "password": password},
		"/api/auth/login":           {"email": bo.Email, "password": password},
		"/api/auth/password/forgot": {"email": bo.Email},
		"/api/auth/password/reset":  {"token": "x", "password": password},
		"/api/admin/invites":        {"email": uuid.NewString() + "@test.local"},
	}
	for path, body := range local {
		if code := anon.errorCode(http.MethodPost, path, body, http.StatusUnauthorized); code != accounts.CodeSignedOut {
			t.Errorf("%s: %q", path, code)
		}
	}

	idp.SignIn(&clienttest.User{Subject: "sub-" + bo.Email, Email: bo.Email, Groups: []string{"admin"}, AMR: []string{"pwd", "mfa"}})
	b := a.browser(t)
	b.visit(kipitid.StartPath)
	b.do(http.MethodPost, kipitid.LinkPath, map[string]string{"password": password}, nil, http.StatusOK)
	if me := b.me(); me.ID != bo.ID || !me.IsAdmin() {
		t.Errorf("me = %+v", me)
	}
	b.do(http.MethodGet, "/api/admin/users", nil, nil, http.StatusOK)
	for path, body := range local {
		if code := b.errorCode(http.MethodPost, path, body, http.StatusNotFound); code != "not_found" {
			t.Errorf("signed in, %s: %q", path, code)
		}
	}

	// kipitid's groups decide who of its accounts is admin, not the admin panel.
	idp.SignIn(&clienttest.User{Subject: "sub-cy-" + bo.Email, Email: "cy-" + bo.Email})
	cy := a.browser(t)
	cy.visit(kipitid.StartPath)
	cyMe := cy.me()
	t.Cleanup(func() { a.db.Delete(&postgres.UserModel{}, "id = ?", cyMe.ID) })
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if code := b.errorCode(method, "/api/admin/users/"+cyMe.ID+"/groups/admin", nil, http.StatusForbidden); code != accounts.CodeAtProvider {
			t.Errorf("%s admin: %q", method, code)
		}
	}
}

// Deleting an account kipitid signs in needs a sign-in there in the last minutes: one on a kipitid session of an
// hour ago is refused until a fresh one (prompt=login). Its next sign-in then makes a new account.
func TestAPIOIDCDeleteAccount(t *testing.T) {
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	a := newTestApp(t, withOIDC(idp, false))
	email := uuid.NewString() + "@test.local"
	t.Cleanup(func() { a.db.Delete(&postgres.UserModel{}, "email = ?", email) })
	cy := clienttest.User{Subject: "sub-" + email, Email: email, AuthTime: time.Now().Add(-time.Hour)}
	idp.SignIn(&cy)
	b := a.browser(t)
	b.visit(kipitid.StartPath)
	me := b.me()
	if code := b.errorCode(http.MethodDelete, "/api/me", map[string]string{"password": ""}, http.StatusForbidden); code != accounts.CodeReauthRequired {
		t.Errorf("delete on an old sign-in: %q", code)
	}
	if at := b.visit(kipitid.StartPath + "?prompt=login&next=/settings/account"); at.String() != appURL+"/settings/account" {
		t.Fatalf("signed in again, landed on %s", at)
	}
	b.do(http.MethodDelete, "/api/me", map[string]string{"password": ""}, nil, http.StatusNoContent)
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	b.visit(kipitid.StartPath)
	if again := b.me(); again.ID == me.ID {
		t.Errorf("same account after deleting it: %+v", again)
	}
}

// Turning local login off ends what passwords signed in: a session from before signs no one in, on a restart with
// LOCAL_LOGIN=false.
func TestAPIOIDCLocalOffEndsPasswordSessions(t *testing.T) {
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	ana := newTestApp(t).signUp(t)
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)
	ana.base = newTestApp(t, withOIDC(idp, true)).url // the same database, restarted with passwords off
	ana.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
}
