//go:build integration

package main

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// Admins need a second factor, those of kipitid's too, unless the server says otherwise (ADMIN_MFA=false); a member
// is no admin either way.
func TestAPIAdminMFA(t *testing.T) {
	for name, tc := range map[string]struct {
		optional          bool
		here, fromKipitid string // the code refusing an admin without a second factor
	}{
		"asked for": {false, accounts.CodeMfaSetupRequired, accounts.CodeProviderMfaRequired},
		"optional":  {true, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			k := clienttest.NewKipitid(t, "kipitrek", oidcSecret)
			a := newTestApp(t, withOIDC(k.Provider, false), func(c *config.Config) { c.AdminMFAOptional = tc.optional })
			t.Cleanup(func() {
				a.db.Exec("DELETE FROM users WHERE id IN (SELECT user_id FROM identities WHERE issuer = ?)", k.URL)
				a.db.Exec("DELETE FROM kipitid_cursors WHERE issuer = ?", k.URL)
			})
			opens := func(c *client, refusal string) {
				t.Helper()
				for _, path := range []string{"/api/admin/users", "/api/admin/audit"} {
					if refusal == "" {
						c.do(http.MethodGet, path, nil, nil, http.StatusOK)
					} else if code := c.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != refusal {
						t.Errorf("%s: %q, want %q", path, code, refusal)
					}
				}
			}

			here := a.signUp(t)
			opens(here, accounts.CodeAdminOnly)
			if err := a.db.Exec("INSERT INTO user_groups (user_id, name) VALUES (?, 'admin')", here.id).Error; err != nil {
				t.Fatal(err)
			}
			opens(here, tc.here)

			ana := person(k, "Ana")
			fromKipitid := a.browser(t)
			k.SignIn(&clienttest.User{Subject: ana.Subject, Email: uuid.NewString() + "@test.local", Name: ana.Name,
				Groups: []string{"kipitrek:admin"}, AMR: []string{"pwd"}, AuthTime: time.Now().Add(time.Second)})
			fromKipitid.visit(kipitid.StartPath)
			opens(fromKipitid, tc.fromKipitid)
		})
	}
}

// The first event after a start deletes those older than the server keeps (a year, AUDIT_RETENTION_DAYS).
func TestAPIAuditRetention(t *testing.T) {
	db := tempDB(t)
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	day := 24 * time.Hour
	for _, age := range []time.Duration{40 * day, 400 * day} {
		if err := postgres.NewAccounts(db).Record(context.Background(), accounts.AuditEvent{
			At: time.Now().Add(-age), Kind: accounts.AuditRegistered, Email: age.String()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		keep time.Duration
		left []string
	}{
		{accounts.KeepAudit, []string{(400 * day).String(), (40 * day).String()}},
		{365 * day, []string{(40 * day).String()}},
		{30 * day, nil},
	} {
		a := serve(t, db, func(c *config.Config) { c.AuditRetention = tc.keep })
		a.visitor(t).do(http.MethodPost, "/api/auth/login", map[string]string{"email": "no@test.local", "password": password}, nil, http.StatusUnauthorized)
		var left []string
		if err := db.Raw("SELECT email FROM audit_events WHERE kind = 'registered' ORDER BY at").Scan(&left).Error; err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(left, tc.left) {
			t.Errorf("kept %s: %v, want %v", tc.keep, left, tc.left)
		}
	}
}
