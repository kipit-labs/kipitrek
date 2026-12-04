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
		return accountstest.Fixture[domain.User]{Repo: uuidKeys{NewAccounts(db)},
			Account: func(u *domain.User) *accounts.Account { return &u.Account }, Issuer: contractIssuer}
	}
}

// uuidKeys gives the contract's "given-id" a uuid: kipitrek's users are keyed by uuid (the module's NewID is
// uuid.NewString), the contract assumes any string. shortcut: drop it once accountstest takes ids from the fixture.
type uuidKeys struct{ *Accounts }

func (k uuidKeys) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	given := u.ID
	if _, err := uuid.Parse(given); given != "" && err != nil {
		u.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(given)).String()
	}
	created, err := k.Accounts.CreateUser(ctx, u)
	if err == nil && given != "" {
		created.ID = given
	}
	return created, err
}

// The store passes the accounts module's contract, as every app's store does.
func TestAccountsContract(t *testing.T) {
	_, fixture := emptied(t)
	accountstest.Run(t, fixture)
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
		a := fx.Repo.(uuidKeys).Accounts
		people := NewPeople(db, contractIssuer)
		return accountstest.KipitidFixture[domain.User]{Fixture: fx, Kipitid: kipitid{a},
			Sync: func(t *testing.T, subject, name string) domain.User {
				t.Helper()
				ctx := context.Background()
				if err := people.UpsertUser(ctx, client.User{Subject: subject, Name: name}); err != nil {
					t.Fatal(err)
				}
				id, err := people.UserID(ctx, subject)
				if err != nil {
					t.Fatal(err)
				}
				u, err := a.GetUser(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				return u
			}}
	})
}
