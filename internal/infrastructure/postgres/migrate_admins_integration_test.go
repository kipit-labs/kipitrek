//go:build integration

package postgres

import (
	"context"
	"maps"
	"testing"
)

// The admins kipitid signs in held the group through kipitid: they become the provider's, unless none would be left
// of the app's own; the oldest admin then stays own.
func TestMigrateProviderAdmins(t *testing.T) {
	for _, c := range []struct {
		name   string
		admins map[string]bool // admin: has a kipitid identity
		want   map[string]bool // admin: by_provider
	}{
		{"an own admin besides", map[string]bool{oldAdmin: false, oldLinked: true, oldPerson: true},
			map[string]bool{oldAdmin: false, oldLinked: true, oldPerson: true}},
		{"only kipitid's", map[string]bool{oldLinked: true, oldPerson: true},
			map[string]bool{oldLinked: false, oldPerson: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			db := tempDB(t)
			if err := migrateAccounts(ctx, db, 2); err != nil {
				t.Fatal(err)
			}
			// oldLinked is older than oldPerson.
			created := map[string]string{oldAdmin: "2026-03-03", oldLinked: "2026-03-01", oldPerson: "2026-03-02"}
			for id, linked := range c.admins {
				if err := db.Exec("INSERT INTO users (id, email, password_hash, created_at) VALUES (?, ?, '', ?)",
					id, id+"@example.com", created[id]).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Exec("INSERT INTO user_groups (user_id, name) VALUES (?, 'admin')", id).Error; err != nil {
					t.Fatal(err)
				}
				if linked {
					if err := db.Exec(`INSERT INTO identities (id, user_id, issuer, subject, created_at)
						VALUES (?, ?, ?, ?, now())`, id, id, oldIssuer, "s-"+id).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			for range 2 { // up, and up again after down
				if err := migrateAccounts(ctx, db, -1); err != nil {
					t.Fatal(err)
				}
				var rows []struct {
					UserID     string
					ByProvider bool
				}
				if err := db.Raw("SELECT user_id, by_provider FROM user_groups WHERE name = 'admin'").Scan(&rows).Error; err != nil {
					t.Fatal(err)
				}
				got := map[string]bool{}
				for _, r := range rows {
					got[r.UserID] = r.ByProvider
				}
				if !maps.Equal(got, c.want) {
					t.Errorf("by_provider = %v, want %v", got, c.want)
				}
				if err := migrateAccounts(ctx, db, 2); err != nil {
					t.Fatal(err)
				}
				if cols := columns(t, db, "user_groups"); len(cols) != 2 {
					t.Errorf("down: user_groups columns %v", cols)
				}
			}
		})
	}
}
