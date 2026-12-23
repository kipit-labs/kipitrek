//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Run with: TEST_DATABASE_URL=... go test -tags integration ./internal/infrastructure/postgres/
func TestHikeRepository(t *testing.T) {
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
	alice, bob := newUser(), newUser()

	h := &domain.Hike{
		ID:     uuid.New(),
		UserID: alice,
		Name:   "Test",
		Segments: []domain.Segment{
			{{Lon: 6.8, Lat: 45.9, Ele: 1000}, {Lon: 6.81, Lat: 45.91, Ele: 1100}},
			{{Lon: 6.82, Lat: 45.92, Ele: 1200}, {Lon: 6.83, Lat: 45.93, Ele: 1300}},
		},
		HikeDerived: domain.HikeDerived{
			BestEfforts: []domain.BestEffort{{DistanceM: 1000, DurationS: 600}},
			Tiles:       []domain.Tile{{X: 8501, Y: 5835}, {X: 8502, Y: 5835}},
		},
		RawGPX:    []byte("<gpx/>"),
		CreatedAt: time.Now(),
	}
	if err := hikes.Create(ctx, h); err != nil {
		t.Fatal(err)
	}
	if got, _ := hikes.Find(ctx, h.ID); got == nil || !slices.Equal(got.BestEfforts, h.BestEfforts) {
		t.Errorf("created best efforts = %+v", got)
	}
	if got, err := hikes.ListTiles(ctx, alice); err != nil || len(got) != 1 || !slices.Equal(got[h.ID], h.Tiles) {
		t.Errorf("alice tiles = %+v, %v", got, err)
	}
	if got, _ := hikes.ListTiles(ctx, bob); len(got) != 0 {
		t.Errorf("bob tiles before tag = %+v", got)
	}

	tracks, err := hikes.ListTracks(ctx, alice, alice, social.Visibilities, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || len(tracks[0].Segments) != 2 || tracks[0].Segments[1][1] != (domain.Point{Lon: 6.83, Lat: 45.93}) {
		t.Fatalf("tracks = %+v", tracks)
	}

	if segs, err := hikes.GetTrack(ctx, h.ID, 0); err != nil || len(segs) != 2 || segs[1][1] != (domain.Point{Lon: 6.83, Lat: 45.93}) {
		t.Errorf("track = %+v, %v", segs, err)
	}
	if _, err := hikes.GetTrack(ctx, uuid.New(), 0); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing track err = %v", err)
	}
	if list, _ := hikes.ListByUser(ctx, bob, bob, social.Visibilities); len(list) != 0 {
		t.Errorf("bob sees %d hikes", len(list))
	}

	// Tagging twice is a no-op; tagged hikes join the user's lists.
	for range 2 {
		if err := hikes.AddParticipant(ctx, h.ID, bob, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := hikes.AddParticipant(ctx, h.ID, uuid.New(), time.Now()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("tag unknown user err = %v", err)
	}
	if ps, err := hikes.ListParticipants(ctx, alice, h.ID); err != nil || len(ps) != 1 || ps[0].ID != bob.String() || ps[0].PasswordHash != "" {
		t.Errorf("participants = %+v, %v", ps, err)
	}
	if list, _ := hikes.ListByUser(ctx, bob, bob, social.Visibilities); len(list) != 1 || list[0].Owner == nil || list[0].Owner.ID != alice.String() || list[0].Owner.PasswordHash != "" {
		t.Errorf("bob's list after tag = %+v", list)
	}
	if list, _ := hikes.ListByUser(ctx, alice, alice, social.Visibilities); len(list) != 1 || len(list[0].Participants) != 1 || list[0].Participants[0].ID != bob.String() || list[0].Participants[0].PasswordHash != "" {
		t.Errorf("alice's list participants = %+v", list)
	}
	if tracks, _ := hikes.ListTracks(ctx, bob, bob, social.Visibilities, 0); len(tracks) != 1 {
		t.Errorf("bob's tracks have %d hikes after tag", len(tracks))
	}
	if got, _ := hikes.ListTiles(ctx, bob); len(got[h.ID]) != 2 {
		t.Errorf("bob tiles after tag = %+v", got)
	}
	if err := hikes.RemoveParticipant(ctx, h.ID, bob); err != nil {
		t.Fatal(err)
	}
	if list, _ := hikes.ListByUser(ctx, bob, bob, social.Visibilities); len(list) != 0 {
		t.Errorf("bob sees %d hikes after untag", len(list))
	}
	if _, err := hikes.GetByID(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob get err = %v", err)
	}
	if raw, err := hikes.GetRawGPX(ctx, alice, h.ID); err != nil || string(raw) != "<gpx/>" {
		t.Errorf("alice raw = %q, %v", raw, err)
	}
	if _, err := hikes.GetRawGPX(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob raw err = %v", err)
	}
	moving, maxEle := int64(3600), 1300.0
	efforts := []domain.BestEffort{{DistanceM: 1000, DurationS: 500}, {DistanceM: 5000, DurationS: 3000}}
	if err := hikes.SaveDerived(ctx, h.ID, domain.HikeDerived{ElevationLossM: 12, MaxEleM: &maxEle, MovingS: &moving, BestEfforts: efforts}, 5); err != nil {
		t.Fatal(err)
	}
	if got, _ := hikes.GetByID(ctx, alice, h.ID); got == nil || got.DerivedVersion != 5 || got.ElevationLossM != 12 ||
		got.MinEleM != nil || got.MaxEleM == nil || *got.MaxEleM != maxEle || got.MovingS == nil || *got.MovingS != moving {
		t.Errorf("after save derived = %+v", got)
	}
	if list, _ := hikes.ListByUser(ctx, alice, alice, social.Visibilities); len(list) != 1 || !slices.Equal(list[0].BestEfforts, efforts) {
		t.Errorf("listed best efforts = %+v", list)
	}
	outdated := func(version int) bool {
		list, err := hikes.ListOutdated(ctx, version, 10000)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range list {
			if o.ID == h.ID {
				return string(o.RawGPX) == "<gpx/>"
			}
		}
		return false
	}
	if outdated(5) || !outdated(6) {
		t.Errorf("outdated(5) = %v, outdated(6) = %v", outdated(5), outdated(6))
	}

	stolen := "Stolen"
	if err := hikes.Update(ctx, bob, h.ID, domain.HikeUpdate{Name: &stolen}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob update err = %v", err)
	}
	name, notes, labels := "Renamed", "Windy", []string{"alps", "snow"}
	if err := hikes.Update(ctx, alice, h.ID, domain.HikeUpdate{Name: &name, Notes: &notes, Labels: &labels}); err != nil {
		t.Errorf("alice update err = %v", err)
	}
	if got, _ := hikes.GetByID(ctx, alice, h.ID); got == nil || got.Name != "Renamed" || got.Notes != "Windy" || !slices.Equal(got.Labels, labels) {
		t.Errorf("after update = %+v", got)
	}
	// Unchanged fields stay, and a new label set replaces the old one.
	labels = []string{"snow", "with dog"}
	if err := hikes.Update(ctx, alice, h.ID, domain.HikeUpdate{Labels: &labels}); err != nil {
		t.Fatal(err)
	}
	if got, _ := hikes.Find(ctx, h.ID); got == nil || got.Name != "Renamed" || !slices.Equal(got.Labels, labels) {
		t.Errorf("after label update = %+v", got)
	}
	if list, _ := hikes.ListByUser(ctx, alice, alice, social.Visibilities); len(list) != 1 || !slices.Equal(list[0].Labels, labels) {
		t.Errorf("list labels = %+v", list)
	}
	if got, err := hikes.ListLabels(ctx, alice); err != nil || !slices.Equal(got, labels) {
		t.Errorf("alice labels = %q, %v", got, err)
	}
	if got, _ := hikes.ListLabels(ctx, bob); len(got) != 0 {
		t.Errorf("bob labels = %q", got)
	}

	started := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	walked := &domain.Hike{
		DistanceM: 1500,
		StartedAt: &started,
		DurationS: 3600,
		Segments:  []domain.Segment{{{Lon: 7, Lat: 46, Ele: 500}, {Lon: 7.01, Lat: 46.01, Ele: 600}}},
		Bounds:    domain.Bounds{MinLon: 7, MinLat: 46, MaxLon: 7.01, MaxLat: 46.01},
		HikeDerived: domain.HikeDerived{
			BestEfforts: []domain.BestEffort{{DistanceM: 1000, DurationS: 900}},
			Tiles:       []domain.Tile{{X: 8510, Y: 5830}},
		},
		RawGPX: []byte("<gpx>walked</gpx>"),
	}
	if err := hikes.ReplaceTrack(ctx, bob, h.ID, walked); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob replace track err = %v", err)
	}
	if err := hikes.ReplaceTrack(ctx, alice, h.ID, walked); err != nil {
		t.Fatal(err)
	}
	got, _ := hikes.GetByID(ctx, alice, h.ID)
	if got == nil || got.Planned || got.Name != "Renamed" || got.DistanceM != 1500 || got.DurationS != 3600 ||
		got.StartedAt == nil || !got.StartedAt.Equal(started) || !slices.Equal(got.BestEfforts, walked.BestEfforts) || got.Bounds != walked.Bounds {
		t.Errorf("after replace track = %+v", got)
	}
	if raw, _ := hikes.GetRawGPX(ctx, alice, h.ID); string(raw) != "<gpx>walked</gpx>" {
		t.Errorf("raw GPX after replace = %q", raw)
	}
	if tiles, _ := hikes.ListTiles(ctx, alice); !slices.Equal(tiles[h.ID], walked.Tiles) {
		t.Errorf("tiles after replace = %+v", tiles)
	}
	if segs, _ := hikes.GetTrack(ctx, h.ID, 0); len(segs) != 1 || segs[0][0].Lon != 7 {
		t.Errorf("track after replace = %+v", segs)
	}
	if err := hikes.Delete(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob delete err = %v", err)
	}
	if err := hikes.Delete(ctx, alice, h.ID); err != nil {
		t.Errorf("alice delete err = %v", err)
	}
}

func TestHikeRepositoryDeleteMany(t *testing.T) {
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
	newHike := func(owner uuid.UUID) uuid.UUID {
		h := &domain.Hike{ID: uuid.New(), UserID: owner, Name: "Hike", CreatedAt: time.Now(),
			Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
		if err := hikes.Create(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	alice, bob := newUser(), newUser()
	a1, a2, a3, b1 := newHike(alice), newHike(alice), newHike(alice), newHike(bob)

	n, err := hikes.DeleteMany(ctx, alice, []uuid.UUID{a1, a2, b1, uuid.New()})
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v; want 2", n, err)
	}
	for id, want := range map[uuid.UUID]bool{a1: false, a2: false, a3: true, b1: true} {
		if _, err := hikes.Find(ctx, id); (err == nil) != want {
			t.Errorf("hike %v exists = %v, want %v", id, err == nil, want)
		}
	}
	if n, err := hikes.DeleteMany(ctx, alice, nil); err != nil || n != 0 {
		t.Errorf("empty = %d, %v", n, err)
	}
}

// A person's pace adds up their done, timed hikes and those they are tagged on, and follows what is recomputed.
func TestSumPace(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	repo := NewHikeRepository(db)
	ana, bo := uuid.MustParse(newPerson("Ana", social.VisibilityPublic)), uuid.MustParse(newPerson("Bo", social.VisibilityPublic))
	add := func(owner uuid.UUID, planned bool, pace ...domain.PaceBucket) uuid.UUID {
		t.Helper()
		h := &domain.Hike{ID: uuid.New(), UserID: owner, Planned: planned, CreatedAt: time.Now(), HikeDerived: domain.HikeDerived{Pace: pace},
			Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
		if err := repo.Create(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	want := func(when string, user uuid.UUID, want ...domain.PaceBucket) {
		t.Helper()
		if got, err := repo.SumPace(ctx, user); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %+v, %v; want %+v", when, got, err, want)
		}
	}
	add(ana, false, domain.PaceBucket{Gradient: -5, DistanceM: 100, MovingS: 80}, domain.PaceBucket{Gradient: 10, DistanceM: 500, MovingS: 900})
	add(ana, true, domain.PaceBucket{Gradient: 10, DistanceM: 9000})
	add(ana, true, domain.PaceBucket{Gradient: 10, DistanceM: 9000, MovingS: 9000}) // planned from someone's recording
	add(ana, false, domain.PaceBucket{Gradient: 0, DistanceM: 700})                 // walked, without times
	add(ana, false)
	bos := add(bo, false, domain.PaceBucket{Gradient: 10, DistanceM: 500, MovingS: 600})
	want("her own", ana, domain.PaceBucket{Gradient: -5, DistanceM: 100, MovingS: 80}, domain.PaceBucket{Gradient: 10, DistanceM: 500, MovingS: 900})

	if err := repo.AddParticipant(ctx, bos, ana, time.Now()); err != nil {
		t.Fatal(err)
	}
	want("tagged", ana, domain.PaceBucket{Gradient: -5, DistanceM: 100, MovingS: 80}, domain.PaceBucket{Gradient: 10, DistanceM: 1000, MovingS: 1500})

	if err := repo.SaveDerived(ctx, bos, domain.HikeDerived{ElevationGainM: 77, Pace: []domain.PaceBucket{{Gradient: 20, DistanceM: 50, MovingS: 90}}}, 1); err != nil {
		t.Fatal(err)
	}
	want("recomputed", bo, domain.PaceBucket{Gradient: 20, DistanceM: 50, MovingS: 90})
	if h, err := repo.Find(ctx, bos); err != nil || h.ElevationGainM != 77 || len(h.Pace) != 1 {
		t.Errorf("recomputed hike %+v, %v", h, err)
	}
	if err := repo.SaveDerived(ctx, bos, domain.HikeDerived{}, 1); err != nil {
		t.Fatal(err)
	}
	want("no elevation any more", bo)
}
