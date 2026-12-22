//go:build integration

package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/client"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

const contractIssuer = "https://id.example.com"

// emptied is a migrated database of the test's own, and a fixture over it emptied for each subtest.
func emptied(t *testing.T) (*gorm.DB, func(t *testing.T) accountstest.Fixture[domain.User]) {
	t.Helper()
	db := tempDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db, func(t *testing.T) accountstest.Fixture[domain.User] {
		t.Helper()
		if err := db.Exec("TRUNCATE users, audit_events, signups, usernames, kipitid_cursors CASCADE").Error; err != nil {
			t.Fatal(err)
		}
		return accountstest.Fixture[domain.User]{Repo: NewAccounts(db),
			Account: func(u *domain.User) *accounts.Account { return &u.Account }, Issuer: contractIssuer, NewID: uuid.NewString}
	}
}

// The store passes the accounts module's contract, as every app's store does.
func TestAccountsContract(t *testing.T) {
	_, fixture := emptied(t)
	accountstest.Run(t, fixture)
	accountstest.RunAgents(t, fixture)
}

// kipitid is the storage half of the app's accounts.Kipitid: what the store keeps of kipitid's world.
type kipitid struct{ *Accounts }

func (kipitid) Linked(context.Context, string) error { return nil }

func (kipitid) Synced(u domain.User) (*time.Time, bool) { return u.SessionsRevokedAt, u.KipitidBanned }

// The store's people of kipitid pass the module's contract for an app whose home provider is kipitid.
func TestAccountsKipitidContract(t *testing.T) {
	db, fixture := emptied(t)
	accountstest.RunKipitid(t, func(t *testing.T) accountstest.KipitidFixture[domain.User] {
		fx := fixture(t)
		a := NewAccounts(db)
		fx.Repo = a.Connected() // the Repo the app hands the service, connected to kipitid
		people := NewPeople(db, contractIssuer)
		// A sync bringing one person, as the puller writes it: them, then the cursor.
		pull := func(t *testing.T, subject, name string) error {
			ctx := t.Context()
			if err := people.UpsertUser(ctx, client.User{Subject: subject, Name: name}); err != nil {
				return err
			}
			return people.SetCursor(ctx, client.Cursor{Epoch: "e", Seq: 1})
		}
		return accountstest.KipitidFixture[domain.User]{Fixture: fx, Kipitid: kipitid{a}, Pull: pull,
			Connected: func(t *testing.T) bool {
				t.Helper()
				c, err := people.Cursor(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				return c != client.Cursor{}
			},
			Ban: func(t *testing.T, id string) {
				t.Helper()
				subject, err := people.Subject(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				if err := people.UpsertUser(t.Context(), client.User{Subject: subject, Name: subject, Banned: true}); err != nil {
					t.Fatal(err)
				}
			},
			Sync: func(t *testing.T, subject, name string) domain.User {
				t.Helper()
				if err := pull(t, subject, name); err != nil {
					t.Fatal(err)
				}
				id, err := people.UserID(t.Context(), subject)
				if err != nil {
					t.Fatal(err)
				}
				u, err := a.GetUser(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				return u
			}}
	})
}
