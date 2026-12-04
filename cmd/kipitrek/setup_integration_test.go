//go:build integration

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// A fresh instance has no account: the first is made with the setup token (SETUP_TOKEN, else printed in the log), as
// admin, and sign-up opens after it. The admin acts as one past a second factor only (an authenticator app here):
// they invite people, and a ban ends the banned one's sessions. Nothing sent of an account shows its secrets.
func TestAPISetup(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	if err := postgres.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const setupToken = "setup-token-0123456789"
	a := serve(t, db, func(c *config.Config) { c.SetupToken = setupToken })
	anon := a.visitor(t)
	if st := anon.state(); !st.SetupRequired || st.RegistrationOpen {
		t.Fatalf("fresh state %+v", st)
	}
	ana := map[string]string{"email": "ana@test.local", "name": "Ana", "password": password}
	if code := anon.errorCode(http.MethodPost, "/api/auth/register", ana, http.StatusForbidden); code != accounts.CodeRegistrationClosed {
		t.Errorf("sign-up before setup: %q", code)
	}
	ana["setupToken"] = "wrong token"
	if code := anon.errorCode(http.MethodPost, "/api/auth/setup", ana, http.StatusUnauthorized); code != accounts.CodeWrongSetupToken {
		t.Errorf("wrong setup token: %q", code)
	}
	ana["setupToken"] = setupToken
	admin := a.visitor(t)
	var me domain.User
	admin.do(http.MethodPost, "/api/auth/setup", ana, &me, http.StatusCreated)
	if !me.IsAdmin() || admin.me().ID != me.ID {
		t.Fatalf("set up %+v", me)
	}
	if code := anon.errorCode(http.MethodPost, "/api/auth/setup", ana, http.StatusBadRequest); code != accounts.CodeSetupDone {
		t.Errorf("setup again: %q", code)
	}
	if st := anon.state(); st.SetupRequired || !st.RegistrationOpen {
		t.Errorf("state after setup %+v", st)
	}

	if code := admin.errorCode(http.MethodGet, "/api/admin/users", nil, http.StatusForbidden); code != accounts.CodeMfaSetupRequired {
		t.Errorf("admin without a second factor: %q", code)
	}
	var totp accounts.TOTPSetup
	admin.do(http.MethodPost, "/api/me/totp", map[string]string{"password": password}, &totp, http.StatusOK)
	admin.do(http.MethodPut, "/api/me/totp", map[string]string{"code": accounts.TOTPCode(totp.Secret, time.Now())}, nil, http.StatusOK)
	users := admin.do(http.MethodGet, "/api/admin/users", nil, nil, http.StatusOK)

	stored, err := postgres.NewAccounts(db).GetUser(ctx, me.ID)
	if err != nil || stored.PasswordHash == "" || stored.TOTPSecret == "" {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	accountstest.NoSecrets(t, stored)
	for _, sent := range [][]byte{users, admin.do(http.MethodGet, "/api/me", nil, nil, http.StatusOK)} {
		for _, secret := range []string{stored.PasswordHash, stored.TOTPSecret, totp.Secret} {
			if bytes.Contains(sent, []byte(secret)) {
				t.Errorf("a secret sent: %s", sent)
			}
		}
	}

	bo := a.visitor(t)
	bo.email = "bo@test.local"
	var invite accounts.InviteLink
	admin.do(http.MethodPost, "/api/admin/invites", map[string]any{"email": bo.email, "send": true}, &invite, http.StatusCreated)
	if !invite.EmailSent || !strings.Contains(invite.Link, "/invite#token=") {
		t.Errorf("invite %+v", invite)
	}
	bo.do(http.MethodPost, "/api/invites/accept", map[string]string{"token": a.token(t, bo.email), "name": "Bo", "password": password}, nil, http.StatusCreated)
	boMe := bo.me()
	if boMe.Email != bo.email || boMe.IsAdmin() {
		t.Errorf("invited %+v", boMe)
	}
	admin.do(http.MethodPut, "/api/admin/users/"+boMe.ID+"/ban", map[string]string{"reason": "spam"}, nil, http.StatusNoContent)
	bo.do(http.MethodGet, "/api/me", nil, nil, http.StatusUnauthorized)
	if code := bo.errorCode(http.MethodPost, "/api/auth/login", map[string]string{"email": bo.email, "password": password}, http.StatusForbidden); code != accounts.CodeBanned {
		t.Errorf("banned sign-in: %q", code)
	}
}

// tempDB is a new, empty database on TEST_DATABASE_URL's server, dropped after the test: a fresh instance.
func tempDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	server, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	closeDB(t, server)
	name := "kipitrek_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := server.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Exec("DROP DATABASE " + name + " WITH (FORCE)").Error; err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	return db
}
