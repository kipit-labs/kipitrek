//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
	"gorm.io/gorm"
)

// socialDB is the PostGIS store the social contract runs on, and how to add
// a user to it (deleted after the test, with what points to them).
func socialDB(t *testing.T) (*gorm.DB, func(name string, v social.Visibility) string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db, func(name string, v social.Visibility) string {
		u := &UserModel{ID: uuid.New(), Email: orNull(uuid.NewString() + "@test.local"), Name: name, PasswordHash: "x", Visibility: string(v), CreatedAt: time.Now()}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
		return u.ID.String()
	}
}

func TestFriendshipRepository(t *testing.T) {
	socialtest.Run(t, func(t *testing.T) socialtest.Fixture {
		db, newPerson := socialDB(t)
		return socialtest.Fixture{Repo: NewFriendshipRepository(db), NewPerson: newPerson,
			NewNotJoined: func(name string, v social.Visibility) string {
				id := newPerson(name, v)
				if err := db.Model(&UserModel{}).Where("id = ?", id).Update("email", nil).Error; err != nil {
					t.Fatal(err)
				}
				return id
			}}
	})
}

// What the contract leaves to each store: kipitrek's ids are uuids, and a
// friendship needs both users.
func TestFriendshipRepositoryIDs(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	friends := NewFriendshipRepository(db)
	ana := newPerson("Ana", social.VisibilityPublic)

	if err := friends.CreateFriendship(ctx, social.Friendship{RequesterID: ana, AddresseeID: uuid.NewString(), CreatedAt: time.Now()}); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("request to an unknown user = %v, want ErrNotFound", err)
	}
	if _, _, err := friends.GetPerson(ctx, "not-a-uuid"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("GetPerson(malformed) = %v, want ErrNotFound", err)
	}
	if _, err := friends.GetFriendship(ctx, ana, "not-a-uuid"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("Get(malformed) = %v, want ErrNotFound", err)
	}
	if err := friends.DeleteFriendship(ctx, ana, "not-a-uuid"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("Delete(malformed) = %v, want ErrNotFound", err)
	}
}
