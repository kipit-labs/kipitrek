//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// openTestDB is the shared, migrated database on TEST_DATABASE_URL: each test removes what it writes there.
func openTestDB(t *testing.T) *gorm.DB {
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
	return db
}

// kipitrek's own settings save the name, the language and the visibility picked here; there is none at kipitid to
// follow. An account made here is private until it says
// otherwise.
func TestUserProfile(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	users := NewAccounts(db)
	u := newAccount(t, db, domain.User{Account: accounts.Account{PasswordHash: "x"}})
	if u.Visibility != social.VisibilityPrivate {
		t.Errorf("a new account's visibility = %q", u.Visibility)
	}
	friends := social.VisibilityFriends
	u.Name, u.Language = "Alain", string(domain.LanguageFrench)
	if err := users.UpdateProfile(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := users.ChooseVisibility(ctx, u.ID, &friends); err != nil {
		t.Fatal(err)
	}
	if err := users.ChooseVisibility(ctx, u.ID, nil); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("following no kipitid: %v", err)
	}
	got, err := users.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Alain" || got.Language != string(domain.LanguageFrench) || got.Visibility != friends || got.VisibilityFrom != "app" {
		t.Fatalf("user = %+v", got)
	}
	for _, id := range []string{uuid.NewString(), "nonsense"} {
		u.ID = id
		if err := users.UpdateProfile(ctx, u); !errors.Is(err, accounts.ErrNotFound) {
			t.Errorf("unknown user %q: got %v", id, err)
		}
		if err := users.ChooseVisibility(ctx, id, &friends); !errors.Is(err, accounts.ErrNotFound) {
			t.Errorf("unknown user %q: got %v", id, err)
		}
	}
}

// Deleting a user takes everything of kipitrek's tied to them along, and nothing of others.
func TestUserDelete(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	users, hikes := NewAccounts(db), NewHikeRepository(db)
	now := time.Now()

	newUser := func() uuid.UUID {
		return uuid.MustParse(newAccount(t, db, domain.User{Account: accounts.Account{PasswordHash: "x"}}).ID)
	}
	newHike := func(owner uuid.UUID) uuid.UUID {
		h := &domain.Hike{ID: uuid.New(), UserID: owner, Name: "Hike", Labels: []string{"alps"}, CreatedAt: now,
			Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
		if err := hikes.Create(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	alice, bob := newUser(), newUser()
	aliceHike, bobHike := newHike(alice), newHike(bob)

	newSession(t, db, alice.String(), "", now)
	rows := []any{
		&FriendshipModel{RequesterID: alice, AddresseeID: bob, CreatedAt: now, AcceptedAt: &now},
		&HikeParticipantModel{HikeID: bobHike, UserID: alice, CreatedAt: now},
		&HikeParticipantModel{HikeID: aliceHike, UserID: bob, CreatedAt: now},
		&HikeKudosModel{HikeID: bobHike, UserID: alice, CreatedAt: now},
		&HikeKudosModel{HikeID: aliceHike, UserID: bob, CreatedAt: now},
		&HikeCommentModel{ID: uuid.New(), HikeID: bobHike, UserID: alice, Body: "nice", CreatedAt: now},
		&HikeCommentModel{ID: uuid.New(), HikeID: aliceHike, UserID: bob, Body: "nice", CreatedAt: now},
	}
	for _, r := range rows {
		if err := db.Omit("Hike", "User", "Requester", "Addressee").Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := users.DeleteUser(ctx, alice.String()); err != nil {
		t.Fatal(err)
	}
	if err := users.DeleteUser(ctx, alice.String()); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("second delete err = %v", err)
	}

	count := func(query string, args ...any) int64 {
		var n int64
		if err := db.Raw(query, args...).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	for name, n := range map[string]int64{
		"hikes":        count("SELECT COUNT(*) FROM hikes WHERE user_id = ?", alice),
		"labels":       count("SELECT COUNT(*) FROM hike_labels WHERE hike_id = ?", aliceHike),
		"sessions":     count("SELECT COUNT(*) FROM sessions WHERE user_id = ?", alice),
		"friendships":  count("SELECT COUNT(*) FROM friendships WHERE requester_id = ? OR addressee_id = ?", alice, alice),
		"participants": count("SELECT COUNT(*) FROM hike_participants WHERE user_id = ? OR hike_id = ?", alice, aliceHike),
		"kudos":        count("SELECT COUNT(*) FROM hike_kudos WHERE user_id = ? OR hike_id = ?", alice, aliceHike),
		"comments":     count("SELECT COUNT(*) FROM hike_comments WHERE user_id = ? OR hike_id = ?", alice, aliceHike),
	} {
		if n != 0 {
			t.Errorf("%d %s left after delete", n, name)
		}
	}
	if n := count("SELECT COUNT(*) FROM hikes WHERE id = ?", bobHike); n != 1 {
		t.Error("bob's hike was deleted")
	}
}
