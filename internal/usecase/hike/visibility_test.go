package hike

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The owner's own visibility on a hike narrows who sees it through everyone on it, never widens it.
func TestUpdateVisibility(t *testing.T) {
	ctx := context.Background()
	owner, tagged := uuid.New(), uuid.New()
	repo := &fakeRepo{public: map[uuid.UUID]bool{}}
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	h, err := svc.Import(ctx, owner, "a.gpx", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	repo.tags = map[uuid.UUID][]uuid.UUID{h.ID: {tagged}}
	sees := func(viewer uuid.UUID) bool {
		_, err := svc.Get(ctx, viewer, h.ID)
		return err == nil
	}
	set := func(v social.Visibility) {
		t.Helper()
		if _, err := svc.Update(ctx, owner, h.ID, domain.HikeUpdate{Visibility: &v}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		own    social.Visibility
		public bool
		anyone bool
	}{
		{"", true, true}, {"private", true, false}, {"friends", true, false}, {"public", true, true},
		{"", true, true}, {"public", false, false}, {"", false, false},
	} {
		repo.public[owner], repo.public[tagged] = c.public, c.public
		set(c.own)
		if got := sees(uuid.Nil); got != c.anyone {
			t.Errorf("own %q, profiles public %v: anyone sees it = %v", c.own, c.public, got)
		}
		if !sees(owner) || !sees(tagged) {
			t.Errorf("own %q: hidden from its own people", c.own)
		}
	}

	var ve *domain.ValidationError
	bad, private := social.Visibility("everyone"), social.VisibilityPrivate
	if _, err := svc.Update(ctx, owner, h.ID, domain.HikeUpdate{Visibility: &bad}); !errors.As(err, &ve) || ve.Code != "invalid_visibility" {
		t.Errorf("unknown visibility: %v", err)
	}
	for _, other := range []uuid.UUID{tagged, uuid.New()} {
		if _, err := svc.Update(ctx, other, h.ID, domain.HikeUpdate{Visibility: &private}); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("someone else set it: %v", err)
		}
	}
}
