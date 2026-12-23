//go:build integration

package main

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// People who sign in with a provider that isn't kipitid can't be taken off it: they would have no way in.
func TestAPILeaveNeverSynced(t *testing.T) {
	db := tempDB(t)
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	idp := clienttest.New(t, "kipitrek", oidcSecret)
	app := serve(t, db, withOIDC(idp, false))
	idp.SignIn(&clienttest.User{Subject: sub("ana"), Email: mail("ana"), Name: "ana"})
	ana := app.browser(t)
	ana.visit(kipitid.StartPath)
	ana.me()

	l := &leaving{t: t, db: db}
	before := rows(t, db)
	if out, err := l.leave(mail("ana"), idp.URL); err == nil || !strings.Contains(err.Error(), "never synced") || out != "" {
		t.Errorf("left: %q, %v", out, err)
	}
	if ts := differ(before, rows(t, db)); len(ts) != 0 {
		t.Errorf("refused, it changed %v", ts)
	}
}

// A sign-in from kipitid waiting for its second factor when kipitrek leaves lets no one in after. Gil, linked without
// the link step (which takes it away), still has his authenticator app.
func TestAPILeaveKipitidMidSignIn(t *testing.T) {
	db := setUp(t)
	l := &leaving{t: t, db: db, app: serve(t, db), k: clienttest.NewKipitid(t, "kipitrek", oidcSecret)}
	gil := l.app.signUp(t)
	var totp accounts.TOTPSetup
	gil.do(http.MethodPost, "/api/me/totp", map[string]string{"password": password}, &totp, http.StatusOK)
	gil.do(http.MethodPut, "/api/me/totp", map[string]string{"code": accounts.TOTPCode(totp.Secret, time.Now())}, nil, http.StatusOK)
	if _, err := postgres.NewAccounts(db).LinkOwedIdentity(t.Context(), accounts.ExternalIdentity{UserID: gil.id, Issuer: l.k.URL, Subject: sub("gil")}); err != nil {
		t.Fatal(err)
	}
	l.profile("gil", social.VisibilityFriends)
	l.profile("ana", social.VisibilityFriends)
	l.connect()
	l.app.sync(t)
	l.at("ana", false)

	l.k.SignIn(&clienttest.User{Subject: sub("gil"), Email: gil.email, Name: "gil", Groups: []string{"kipitrek:admin"}, AuthTime: time.Now().Add(time.Second)})
	b := l.app.browser(t)
	b.visit(kipitid.StartPath)
	var state struct{ MFA []string }
	b.do(http.MethodGet, "/api/auth/state", nil, &state, http.StatusOK)
	if len(state.MFA) == 0 {
		t.Fatal("gil isn't asked for his second factor")
	}
	if _, err := l.leave(mail("ana"), l.k.URL); err != nil {
		t.Fatal(err)
	}
	// The step after now's: a code is good once, and the set-up used now's.
	b.do(http.MethodPost, "/api/auth/mfa", map[string]string{"code": accounts.TOTPCode(totp.Secret, time.Now().Add(30*time.Second))}, nil, http.StatusBadRequest)
	b.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	if u, err := postgres.NewAccounts(db).GetUser(t.Context(), gil.id); err != nil || slices.Contains(u.Groups, accounts.GroupAdmin) {
		t.Errorf("gil = %+v, %v", u, err)
	}
}

// The command writes to the audit log, so it prunes it too: by the server's setting, not the module's year.
func TestAPILeaveKipitidAuditRetention(t *testing.T) {
	db := setUp(t)
	l := &leaving{t: t, db: db, app: serve(t, db), k: clienttest.NewKipitid(t, "kipitrek", oidcSecret)}
	l.profile("ana", social.VisibilityFriends)
	l.connect()
	l.app.sync(t)
	l.at("ana", false)
	if err := postgres.NewAccounts(db).Record(t.Context(), accounts.AuditEvent{
		At: time.Now().Add(-400 * 24 * time.Hour), Kind: accounts.AuditBanned, Email: "old@trek.test"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		keep time.Duration
		left int64
	}{{accounts.KeepAudit, 1}, {500 * 24 * time.Hour, 1}, {365 * 24 * time.Hour, 0}} {
		cfg := &config.Config{AppURL: appURL, OIDCIssuer: l.k.URL, AuditRetention: tc.keep}
		if err := leaveKipitid(t.Context(), cfg, db, mail("ana"), io.Discard); err != nil {
			t.Fatal(err)
		}
		var left int64
		if err := db.Table("audit_events").Where("email = 'old@trek.test'").Count(&left).Error; err != nil || left != tc.left {
			t.Errorf("kept %s: %d old events, want %d (%v)", tc.keep, left, tc.left, err)
		}
	}
}
