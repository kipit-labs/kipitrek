//go:build integration

package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

type notifyFixture struct {
	t                *testing.T
	db               *gorm.DB
	repo             *NotificationRepository
	in               *InteractionRepository
	hikes            *HikeRepository
	friends          *FriendshipRepository
	ana, bo, cy      string
	hike             string // ana's
	start            time.Time
	anaID, boID, hID uuid.UUID
}

func newNotifyFixture(t *testing.T) *notifyFixture {
	db, newPerson := socialDB(t)
	f := &notifyFixture{t: t, db: db, repo: NewNotificationRepository(db, true), in: NewInteractionRepository(db),
		hikes: NewHikeRepository(db), friends: NewFriendshipRepository(db),
		ana: newPerson("Ana", social.VisibilityPublic), bo: newPerson("Bo", social.VisibilityPublic), cy: newPerson("Cy", social.VisibilityPublic),
		start: time.Date(2026, 5, 1, 8, 0, 0, 123456000, time.UTC)}
	f.hike = newHike(t, db, f.ana)
	f.anaID, f.boID, f.hID = uuid.MustParse(f.ana), uuid.MustParse(f.bo), uuid.MustParse(f.hike)
	return f
}

func (f *notifyFixture) at(minutes int) time.Time {
	return f.start.Add(time.Duration(minutes) * time.Minute)
}

func (f *notifyFixture) ok(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

// want checks user's notifications, "type actor actors read", newest first, and that the unread count agrees.
func (f *notifyFixture) want(user, when string, want ...string) []domain.Notification {
	f.t.Helper()
	ctx, id := context.Background(), uuid.MustParse(user)
	ns, err := f.repo.List(ctx, id, nil, 50)
	f.ok(err)
	got, unread := []string{}, 0
	for _, n := range ns {
		s := fmt.Sprintf("%s %s %d", n.Type, n.ActorName, n.Actors)
		if n.Read {
			s += " read"
		} else {
			unread++
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		f.t.Errorf("%s: got %q, want %q", when, got, want)
	}
	if n, err := f.repo.CountUnread(ctx, id); err != nil || n != unread {
		f.t.Errorf("%s: %d unread, %v; want %d", when, n, err, unread)
	}
	return ns
}

// Each kind of event is one notification, for the person it concerns alone, gone once undone.
func TestNotificationsPerEvent(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		do   func(f *notifyFixture) (undo func() error)
		to   func(f *notifyFixture) string
		want string
	}{
		{"kudos", func(f *notifyFixture) func() error {
			f.ok(f.in.AddKudos(ctx, f.hike, f.bo, f.at(1)))
			return func() error { return f.in.RemoveKudos(ctx, f.hike, f.bo) }
		}, func(f *notifyFixture) string { return f.ana }, "kudos Bo 1"},
		{"comment", func(f *notifyFixture) func() error {
			c, err := f.in.CreateComment(ctx, social.Comment{ItemID: f.hike, Author: social.Person{ID: f.bo}, Body: "Nice", CreatedAt: f.at(1)})
			f.ok(err)
			return func() error { return f.in.DeleteComment(ctx, c.ID) }
		}, func(f *notifyFixture) string { return f.ana }, "comment Bo 1"},
		{"tag", func(f *notifyFixture) func() error {
			f.ok(f.hikes.AddParticipant(ctx, f.hID, f.boID, f.at(1)))
			return func() error { return f.hikes.RemoveParticipant(ctx, f.hID, f.boID) }
		}, func(f *notifyFixture) string { return f.bo }, "tagged Ana 1"},
		{"friend request", func(f *notifyFixture) func() error {
			f.ok(f.friends.CreateFriendship(ctx, social.Friendship{RequesterID: f.bo, AddresseeID: f.ana, CreatedAt: f.at(1)}))
			return func() error { return f.friends.DeleteFriendship(ctx, f.bo, f.ana) }
		}, func(f *notifyFixture) string { return f.ana }, "friend_request Bo 1"},
		{"friend request accepted", func(f *notifyFixture) func() error {
			f.ok(f.friends.CreateFriendship(ctx, social.Friendship{RequesterID: f.ana, AddresseeID: f.bo, CreatedAt: f.at(0)}))
			f.ok(f.friends.AcceptFriendship(ctx, f.ana, f.bo, f.at(1)))
			return func() error { return f.friends.DeleteFriendship(ctx, f.ana, f.bo) }
		}, func(f *notifyFixture) string { return f.ana }, "friend_accepted Bo 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNotifyFixture(t)
			undo := tc.do(f)
			for _, p := range []string{f.ana, f.bo, f.cy} {
				if p == tc.to(f) {
					ns := f.want(p, "after", tc.want)
					if about := strings.HasPrefix(tc.name, "friend"); len(ns) == 1 && (ns[0].HikeID == nil) != about {
						t.Errorf("hike %v", ns[0].HikeID)
					}
				} else {
					f.want(p, "someone else")
				}
			}
			f.ok(undo())
			f.want(tc.to(f), "undone")
		})
	}
}

func TestNotificationsGroupAndLeaveOut(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t)
	f.ok(f.in.AddKudos(ctx, f.hike, f.ana, f.at(9))) // one's own
	f.want(f.ana, "own kudos")
	f.ok(f.in.AddKudos(ctx, f.hike, f.bo, f.at(1)))
	f.ok(f.in.AddKudos(ctx, f.hike, f.cy, f.at(2)))
	f.want(f.ana, "two kudos", "kudos Cy 2")

	for _, ban := range []string{"banned_at = now()", "kipitid_banned = true"} {
		f.ok(f.db.Exec("UPDATE users SET "+ban+" WHERE id = ?", f.cy).Error)
		f.want(f.ana, ban, "kudos Bo 1")
		f.ok(f.db.Exec("UPDATE users SET banned_at = NULL, kipitid_banned = false WHERE id = ?", f.cy).Error)
	}

	f.ok(f.friends.CreateFriendship(ctx, social.Friendship{RequesterID: f.bo, AddresseeID: f.ana, CreatedAt: f.at(3)}))
	f.want(f.ana, "with a request", "friend_request Bo 1", "kudos Cy 2")
	f.repo.friends = false
	f.want(f.ana, "friendships left to kipitid", "kudos Cy 2")

	f.ok(f.db.Delete(&UserModel{}, "id = ?", f.cy).Error)
	f.want(f.ana, "an account deleted", "kudos Bo 1")
}

func TestMarkNotificationsRead(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t)
	comment := func(who string, minutes int) {
		t.Helper()
		_, err := f.in.CreateComment(ctx, social.Comment{ItemID: f.hike, Author: social.Person{ID: who}, Body: "Nice", CreatedAt: f.at(minutes)})
		f.ok(err)
	}
	f.ok(f.in.AddKudos(ctx, f.hike, f.bo, f.at(1)))
	comment(f.bo, 2)
	ns := f.want(f.ana, "new", "comment Bo 1", "kudos Bo 1")

	// Someone else's, or nothing: no row is kept for it.
	f.ok(f.repo.MarkRead(ctx, f.boID, ns[1].ID, f.at(5)))
	f.ok(f.repo.MarkRead(ctx, f.anaID, "made up", f.at(5)))
	f.ok(f.repo.MarkRead(ctx, f.boID, "", f.at(5)))
	var rows int64
	f.db.Model(&NotificationReadModel{}).Where("user_id IN ?", []string{f.ana, f.bo}).Count(&rows)
	if rows != 0 {
		t.Errorf("%d rows kept for nothing", rows)
	}

	f.ok(f.repo.MarkRead(ctx, f.anaID, ns[1].ID, ns[1].At))
	f.want(f.ana, "one read", "comment Bo 1", "kudos Bo 1 read")

	// What came after the list was read stays unread, and a later mark can't cover what is still to come.
	comment(f.cy, 3)
	f.ok(f.repo.MarkRead(ctx, f.anaID, "", ns[0].At))
	f.want(f.ana, "all read, but the newer", "comment Cy 2", "kudos Bo 1 read")
	f.ok(f.repo.MarkRead(ctx, f.anaID, "", f.at(1000)))
	f.want(f.ana, "all read", "comment Cy 2 read", "kudos Bo 1 read")
	comment(f.bo, 4)
	f.want(f.ana, "unread again", "comment Bo 2", "kudos Bo 1 read")
	f.ok(f.repo.MarkRead(ctx, f.anaID, "", f.at(0))) // an older mark takes nothing back
	f.want(f.ana, "an old mark", "comment Bo 2", "kudos Bo 1 read")
}

func TestNotificationPages(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t)
	// Three at the same instant: the ID tells them apart.
	for range 2 {
		f.ok(f.in.AddKudos(ctx, newHike(t, f.db, f.ana), f.bo, f.at(1)))
	}
	f.ok(f.in.AddKudos(ctx, f.hike, f.bo, f.at(1)))
	all := f.want(f.ana, "all", "kudos Bo 1", "kudos Bo 1", "kudos Bo 1")
	var got []domain.Notification
	var after *domain.NotificationCursor
	for range 5 {
		page, err := f.repo.List(ctx, f.anaID, after, 1)
		f.ok(err)
		if len(page) == 0 {
			break
		}
		got = append(got, page...)
		after = &domain.NotificationCursor{At: page[0].At, ID: page[0].ID}
	}
	if len(got) != 3 || got[0].ID != all[0].ID || got[1].ID != all[1].ID || got[2].ID != all[2].ID {
		t.Errorf("one by one %+v, want %+v", got, all)
	}
}

// Upgrading, what already happened is read: only what comes next is news.
func TestNotificationsStartRead(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t)
	f.ok(f.in.AddKudos(ctx, f.hike, f.bo, f.at(1)))
	tx := f.db.Begin()
	defer tx.Rollback()
	f.ok(tx.Exec("DROP TABLE notification_reads").Error)
	f.ok(migrateNotifications(tx))
	f.repo.db = tx
	f.want(f.ana, "upgraded", "kudos Bo 1 read")
	f.ok(migrateNotifications(tx)) // once only
	f.ok(NewInteractionRepository(tx).AddKudos(ctx, f.hike, f.cy, time.Now().Add(time.Minute)))
	f.ok(migrateNotifications(tx))
	f.want(f.ana, "since", "kudos Cy 2")
}
