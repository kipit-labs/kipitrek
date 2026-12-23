//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// newHike adds a hike owned by owner; deleting the owner deletes it.
func newHike(t *testing.T, db *gorm.DB, owner string) string {
	t.Helper()
	h := &domain.Hike{ID: uuid.New(), UserID: uuid.MustParse(owner), Name: "Hike", CreatedAt: time.Now(),
		Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
	if err := NewHikeRepository(db).Create(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	return h.ID.String()
}

func TestInteractionRepository(t *testing.T) {
	socialtest.RunInteractions(t, func(t *testing.T) socialtest.InteractionFixture {
		db, newPerson := socialDB(t)
		return socialtest.InteractionFixture{
			Repo:      NewInteractionRepository(db),
			NewPerson: newPerson,
			NewItem:   func(owner string) string { return newHike(t, db, owner) },
			Block: func(blocker, blocked string) error {
				return NewFriendshipRepository(db).CreateBlock(context.Background(), social.Block{BlockerID: blocker, BlockedID: blocked, CreatedAt: time.Now()})
			},
		}
	})
}

// What the contract leaves to each store: kudos and comments need a hike,
// and go with it.
func TestInteractionRepositoryHikes(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	repo := NewInteractionRepository(db)
	ana, bo := newPerson("Ana", social.VisibilityPublic), newPerson("Bo", social.VisibilityPublic)
	h := newHike(t, db, ana)

	if err := repo.AddKudos(ctx, uuid.NewString(), bo, time.Now()); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("kudos on a missing hike = %v, want ErrNotFound", err)
	}
	if _, err := repo.CreateComment(ctx, social.Comment{ItemID: "not-a-uuid", Author: social.Person{ID: bo}, Body: "hi"}); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("comment on a malformed id = %v, want ErrNotFound", err)
	}
	if _, err := repo.CreateComment(ctx, social.Comment{ItemID: h, Author: social.Person{ID: bo}, Body: "hi", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddKudos(ctx, h, bo, time.Now()); err != nil {
		t.Fatal(err)
	}
	if c, err := repo.InteractionCounts(ctx, "", []string{h, "not-a-uuid"}); err != nil || c[h] != (social.Counts{Kudos: 1, Comments: 1}) {
		t.Errorf("Counts signed out = %+v, %v", c, err)
	}

	if err := NewHikeRepository(db).Delete(ctx, uuid.MustParse(ana), uuid.MustParse(h)); err != nil {
		t.Fatal(err)
	}
	var left int64
	db.Model(&HikeCommentModel{}).Where("hike_id = ?", h).Count(&left)
	if left != 0 {
		t.Errorf("%d comments left after hike delete", left)
	}
}
