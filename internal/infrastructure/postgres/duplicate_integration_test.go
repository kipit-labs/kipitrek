//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func TestFindDuplicate(t *testing.T) {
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
	hikes := NewHikeRepository(db)
	newUser := func() uuid.UUID {
		u := &UserModel{ID: uuid.New(), Email: orNull(uuid.NewString() + "@test.local"), PasswordHash: "x", CreatedAt: time.Now()}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
		return u.ID
	}
	alice, bob, carol := newUser(), newUser(), newUser()

	start := time.Date(2026, 5, 2, 8, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { s := start.Add(d); return &s }
	// A diagonal route of about 2.7 km, moved east by dLon (0.0005 is about 40 m).
	hike := func(started *time.Time, dLon float64) *domain.Hike {
		return &domain.Hike{ID: uuid.New(), UserID: alice, Name: "Lac Blanc", StartedAt: started, DistanceM: 2700, CreatedAt: time.Now(),
			Segments: []domain.Segment{{{Lon: 6.80 + dLon, Lat: 45.90}, {Lon: 6.81 + dLon, Lat: 45.91}, {Lon: 6.82 + dLon, Lat: 45.92}}},
			Bounds:   domain.Bounds{MinLon: 6.80 + dLon, MinLat: 45.90, MaxLon: 6.82 + dLon, MaxLat: 45.92}}
	}
	with := func(h *domain.Hike, change func(*domain.Hike)) *domain.Hike { change(h); return h }
	plan := func(h *domain.Hike) { h.Planned = true }
	longer := func(h *domain.Hike) { h.DistanceM = 2900 }

	stored := hike(at(0), 0)
	if err := hikes.Create(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if err := hikes.AddParticipant(ctx, stored.ID, bob, time.Now()); err != nil {
		t.Fatal(err)
	}
	check := func(name string, user uuid.UUID, h *domain.Hike, want bool) {
		t.Helper()
		got, err := hikes.FindDuplicate(ctx, user, h, 2*time.Minute, 50)
		if want && (err != nil || got.ID != stored.ID) || !want && !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	check("same", alice, hike(at(0), 0), true)
	check("other watch, a minute later and 40 m off", alice, hike(at(time.Minute), 0.0005), true)
	check("other watch, longer", alice, with(hike(at(0), 0), longer), true)
	check("tagged on it", bob, hike(at(0), 0), true)
	check("someone else's", carol, hike(at(0), 0), false)
	check("another day", alice, hike(at(24*time.Hour), 0), false)
	check("160 m off", alice, hike(at(0), 0.002), false)
	check("no time", alice, hike(nil, 0), true)
	check("no time, longer", alice, with(hike(nil, 0), longer), false)
	check("planned again", alice, with(hike(nil, 0), plan), false)

	stored = with(hike(nil, 0), plan)
	if err := hikes.Create(ctx, stored); err != nil {
		t.Fatal(err)
	}
	check("planned twice", alice, with(hike(nil, 0), plan), true)
}
