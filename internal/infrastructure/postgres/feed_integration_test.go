//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func TestListFeed(t *testing.T) {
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
	hikes, friends := NewHikeRepository(db), NewFriendshipRepository(db)

	newUser := func(v social.Visibility) uuid.UUID {
		u := &UserModel{ID: uuid.New(), Email: orNull(uuid.NewString() + "@test.local"), PasswordHash: "x", Visibility: string(v), CreatedAt: time.Now()}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
		return u.ID
	}
	me, sharing, private, stranger := newUser(social.VisibilityPrivate), newUser(social.VisibilityFriends), newUser(social.VisibilityPrivate), newUser(social.VisibilityPublic)
	for _, f := range []uuid.UUID{sharing, private} {
		if err := friends.CreateFriendship(ctx, social.Friendship{RequesterID: f.String(), AddresseeID: me.String(), CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := friends.AcceptFriendship(ctx, f.String(), me.String(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	day := func(d int) *time.Time { v := time.Date(2026, 7, d, 8, 0, 0, 0, time.UTC); return &v }
	add := func(owner uuid.UUID, name string, started *time.Time, planned bool) uuid.UUID {
		h := &domain.Hike{ID: uuid.New(), UserID: owner, Name: name, StartedAt: started, Planned: planned, CreatedAt: time.Now(),
			Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
		if err := hikes.Create(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	older := add(sharing, "friend, older", day(1), false)
	add(sharing, "friend, planned", day(9), true)
	newer := add(sharing, "friend, newer", day(5), false)
	add(private, "private friend", day(6), false)
	add(stranger, "stranger", day(7), false)
	tagged := add(stranger, "stranger tagged me", day(3), false)
	if err := hikes.AddParticipant(ctx, tagged, me, time.Now()); err != nil {
		t.Fatal(err)
	}
	add(me, "mine", day(8), false)

	page, err := hikes.ListFeed(ctx, me, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].ID != newer || page[1].ID != tagged || page[0].Owner == nil || len(page[1].Participants) != 1 {
		t.Fatalf("first page = %+v", page)
	}
	rest, err := hikes.ListFeed(ctx, me, &domain.FeedCursor{At: *page[1].StartedAt, ID: page[1].ID}, 2)
	if err != nil || len(rest) != 1 || rest[0].ID != older {
		t.Errorf("second page = %+v, %v", rest, err)
	}
}

// The feed filters visibility in SQL: every case of the shared rule runs
// against it, a hike's cap through its owner (kept at a link to kipitid)
// included, which shows it only as far as both the owner and the cap do.
func TestFeedVisibility(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	hikes, friends := NewHikeRepository(db), NewFriendshipRepository(db)
	inFeed := func(owner social.Visibility, rel social.Relation) bool {
		for _, c := range socialtest.VisibilityCases {
			if c.Owner == owner && c.Item == "" && c.Relation == rel {
				return c.InFeed()
			}
		}
		t.Fatalf("no case for %s, %s", owner, rel)
		return false
	}
	for _, c := range socialtest.VisibilityCases {
		owner := newPerson("Owner", c.Owner)
		viewer := newPerson("Viewer", social.VisibilityPrivate)
		switch c.Relation {
		case social.RelationSelf:
			viewer = owner
		case social.RelationFriends, social.RelationOutgoing:
			if err := friends.CreateFriendship(ctx, social.Friendship{RequesterID: viewer, AddresseeID: owner, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		case social.RelationBlocked, social.RelationHidden:
			// Friends all the same, which a block ends: the feed must not count on it.
			if err := friends.CreateBlock(ctx, blockOf(c.Relation, viewer, owner)); err != nil {
				t.Fatal(err)
			}
			befriend(t, friends, viewer, owner, true)
		case social.RelationIncoming:
			if err := friends.CreateFriendship(ctx, social.Friendship{RequesterID: owner, AddresseeID: viewer, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		if c.Relation == social.RelationFriends {
			if err := friends.AcceptFriendship(ctx, viewer, owner, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		h := newHike(t, db, owner)
		if c.Item != "" {
			db.Model(&HikeModel{}).Where("id = ?", h).Update("visibility", string(c.Item))
		}
		feed, err := hikes.ListFeed(ctx, uuid.MustParse(viewer), nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		got := len(feed) == 1 && feed[0].ID.String() == h
		if want := inFeed(c.Owner, c.Relation) && (c.Item == "" || inFeed(c.Item, c.Relation)); got != want {
			t.Errorf("owner %s, cap %q, viewer %s: in feed %v, want %v", c.Owner, c.Item, c.Relation, got, want)
		}
	}
}
