//go:build integration

package postgres

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// kipitid's sync writes the avatar id, on people it makes and updates; no one else has one.
func TestAvatarID(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	users := NewAccounts(p.db)
	sub := uuid.NewString()
	for range 2 { // made, then updated, from before the column
		if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana"}); err != nil {
			t.Fatal(err)
		}
		if got := p.user(t, sub).AvatarID; got != sub {
			t.Errorf("avatar id = %q, want the subject %q", got, sub)
		}
		if err := p.db.Exec("UPDATE users SET avatar_id = '' WHERE id = ?", p.user(t, sub).ID).Error; err != nil {
			t.Fatal(err)
		}
	}

	local := newAccount(t, p.db, domain.User{})
	other, err := users.CreateExternalUser(ctx, domain.User{Account: accounts.Account{ID: uuid.NewString(),
		Email: uuid.NewString() + "@example.com", CreatedAt: time.Now()}, Visibility: social.VisibilityPrivate},
		accounts.ExternalIdentity{Issuer: "https://other.example.com", Subject: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Exec("DELETE FROM users WHERE id = ?", other.ID) })
	for _, id := range []string{local.ID, other.ID} {
		if u, err := users.GetUser(ctx, id); err != nil || u.AvatarID != "" {
			t.Errorf("not of kipitid's world: %+v, %v", u, err)
		}
	}
}

// The people kipitid's sync reached before the column get their id there; never the subject at another provider, or at a
// kipitid the app left.
func TestMigrateAvatarID(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrateAccounts(ctx, db, 7); err != nil {
		t.Fatal(err)
	}
	left := accounts.LeftIssuer("https://left.example.com")
	for _, issuer := range []string{oldIssuer, left} {
		if err := db.Exec("INSERT INTO kipitid_cursors (issuer, epoch, seq) VALUES (?, 'e', 1)", issuer).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id, issuer := range map[string]string{oldLinked: oldIssuer, oldPerson: "https://other.example.com", oldBanned: left, oldAdmin: ""} {
		if err := db.Exec("INSERT INTO users (id, password_hash, created_at) VALUES (?, '', now())", id).Error; err != nil {
			t.Fatal(err)
		}
		if issuer == "" {
			continue
		}
		if err := db.Exec("INSERT INTO identities (id, user_id, issuer, subject, created_at) VALUES (?, ?, ?, ?, now())",
			id, id, issuer, "s-"+id).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var rows []struct{ ID, AvatarID string }
	if err := db.Raw("SELECT id, avatar_id FROM users").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.ID] = r.AvatarID
	}
	if want := map[string]string{oldLinked: "s-" + oldLinked, oldPerson: "", oldBanned: "", oldAdmin: ""}; !maps.Equal(got, want) {
		t.Errorf("avatar ids = %v, want %v", got, want)
	}
}
