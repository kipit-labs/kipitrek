package hike

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

var twoPoints = []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 7, Lat: 46, Ele: 10}}}

func TestImport(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{}
	user := uuid.New()

	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Name: " Lac Blanc ", Segments: twoPoints, DistanceM: 1200}}, ownerOnly{})
	h, err := svc.Import(ctx, user, "x.gpx", []byte("raw"))
	if err != nil {
		t.Fatal(err)
	}
	if h.Name != "Lac Blanc" || h.UserID != user || string(h.RawGPX) != "raw" || h.DistanceM != 1200 {
		t.Errorf("unexpected hike: %+v", h)
	}
	if h.Bounds != (domain.Bounds{MinLon: 6, MinLat: 45, MaxLon: 7, MaxLat: 46}) {
		t.Errorf("bounds = %+v", h.Bounds)
	}
	if len(repo.hikes) != 1 {
		t.Errorf("hike not stored")
	}
}

func TestImportNameFallsBackToFilename(t *testing.T) {
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	h, err := svc.Import(context.Background(), uuid.New(), "dir/Morning hike.gpx", nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.Name != "Morning hike" {
		t.Errorf("name = %q", h.Name)
	}
}

func TestImportRejectsInvalid(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeRepo{}, fakeParser{err: domain.ErrInvalidGPX}, ownerOnly{})
	if _, err := svc.Import(ctx, uuid.New(), "a.gpx", nil); !errors.Is(err, domain.ErrInvalidGPX) {
		t.Errorf("err = %v", err)
	}

	onePoint := []domain.Segment{{{Lon: 1, Lat: 1}}}
	svc = NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: onePoint}}, ownerOnly{})
	if _, err := svc.Import(ctx, uuid.New(), "a.gpx", nil); !errors.Is(err, domain.ErrInvalidGPX) {
		t.Errorf("single point err = %v", err)
	}
}

func TestUserScoping(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{}
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	alice, bob := uuid.New(), uuid.New()

	h, err := svc.Import(ctx, alice, "a.gpx", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob get err = %v", err)
	}
	if err := svc.Delete(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob delete err = %v", err)
	}
	if list, _ := svc.List(ctx, bob, bob); len(list) != 0 {
		t.Errorf("bob sees %d hikes", len(list))
	}
	if _, err := svc.List(ctx, bob, alice); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob lists alice's hikes: err = %v", err)
	}
	if _, err := svc.Tracks(ctx, uuid.Nil, alice); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("anonymous tracks err = %v", err)
	}
}

func TestSharedHikesAreReadOnly(t *testing.T) {
	ctx := context.Background()
	alice, bob := uuid.New(), uuid.New()
	repo := &fakeRepo{public: map[uuid.UUID]bool{alice: true}}
	samples := []domain.Sample{{Lon: 6, Lat: 45}, {Lon: 6, Lat: 45.001}}
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}, samples: samples},
		ownerOnly{shared: map[uuid.UUID]bool{alice: true}})

	h, err := svc.Import(ctx, alice, "a.gpx", []byte("raw"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Get(ctx, bob, h.ID); err != nil || got.ID != h.ID {
		t.Errorf("bob get = %+v, %v", got, err)
	}
	if list, err := svc.List(ctx, bob, alice); err != nil || len(list) != 1 {
		t.Errorf("bob list = %d hikes, %v", len(list), err)
	}
	if p, err := svc.Profile(ctx, uuid.Nil, h.ID); err != nil || len(p.Points) != 2 {
		t.Errorf("anonymous profile = %+v, %v", p, err)
	}
	if _, raw, err := svc.GPX(ctx, bob, h.ID); err != nil || string(raw) != "raw" {
		t.Errorf("bob gpx = %q, %v", raw, err)
	}
	if _, err := svc.Update(ctx, bob, h.ID, rename("Mine now")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob rename err = %v", err)
	}
	if err := svc.Delete(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob delete err = %v", err)
	}
}

func TestProfileScopedToOwner(t *testing.T) {
	ctx := context.Background()
	samples := []domain.Sample{{Lon: 6, Lat: 45}, {Lon: 6, Lat: 45.001}}
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}, samples: samples}, ownerOnly{})
	alice, bob := uuid.New(), uuid.New()

	h, err := svc.Import(ctx, alice, "a.gpx", []byte("raw"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.Profile(ctx, alice, h.ID)
	if err != nil || len(p.Points) != 2 {
		t.Fatalf("profile = %+v, %v", p, err)
	}
	if _, err := svc.Profile(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob profile err = %v", err)
	}
	if _, _, err := svc.GPX(ctx, bob, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob gpx err = %v", err)
	}
}

func TestRename(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Name: "Old", Segments: twoPoints}}, ownerOnly{})
	alice, bob := uuid.New(), uuid.New()
	h, err := svc.Import(ctx, alice, "a.gpx", nil)
	if err != nil {
		t.Fatal(err)
	}

	got, err := svc.Update(ctx, alice, h.ID, rename("  Lac Blanc  "))
	if err != nil || got.Name != "Lac Blanc" {
		t.Fatalf("rename = %+v, %v", got, err)
	}

	var ve *domain.ValidationError
	if _, err := svc.Update(ctx, alice, h.ID, rename("   ")); !errors.As(err, &ve) {
		t.Errorf("empty name err = %v", err)
	}
	if _, err := svc.Update(ctx, alice, h.ID, rename(strings.Repeat("é", MaxNameLength+1))); !errors.As(err, &ve) {
		t.Errorf("long name err = %v", err)
	}
	if _, err := svc.Update(ctx, alice, h.ID, rename(strings.Repeat("é", MaxNameLength))); err != nil {
		t.Errorf("max length name err = %v", err)
	}
	if _, err := svc.Update(ctx, bob, h.ID, rename("Mine now")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob rename err = %v", err)
	}
}

func TestTagging(t *testing.T) {
	ctx := context.Background()
	alice, bob, carol, stranger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	repo := &fakeRepo{public: map[uuid.UUID]bool{bob: true}}
	// Alice is private; Bob's hikes are shared with everyone.
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}},
		ownerOnly{shared: map[uuid.UUID]bool{bob: true}, friends: map[uuid.UUID]bool{alice: true, bob: true}})

	h, err := svc.Import(ctx, alice, "a.gpx", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, stranger, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("stranger sees untagged private hike: err = %v", err)
	}

	var ve *domain.ValidationError
	if err := svc.Tag(ctx, alice, h.ID, carol); !errors.As(err, &ve) {
		t.Errorf("tag non-friend err = %v", err)
	}
	if err := svc.Tag(ctx, alice, h.ID, alice); !errors.As(err, &ve) {
		t.Errorf("tag self err = %v", err)
	}
	if err := svc.Tag(ctx, bob, h.ID, alice); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("non-owner tag err = %v", err)
	}
	if err := svc.Tag(ctx, alice, h.ID, bob); err != nil {
		t.Fatal(err)
	}

	if list, _ := svc.List(ctx, bob, bob); len(list) != 1 {
		t.Errorf("tagged hike not in bob's list: %d hikes", len(list))
	}
	// Tagging Bob shares the hike with whoever can see Bob's hikes.
	got, err := svc.Get(ctx, stranger, h.ID)
	if err != nil || len(got.Participants) != 1 || got.Participants[0].ID != bob.String() {
		t.Fatalf("get via participant = %+v, %v", got, err)
	}
	if _, err := svc.Update(ctx, bob, h.ID, rename("Mine now")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("participant rename err = %v", err)
	}

	if err := svc.Untag(ctx, stranger, h.ID, bob); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("stranger untag err = %v", err)
	}
	if err := svc.Untag(ctx, bob, h.ID, bob); err != nil {
		t.Fatal(err)
	}
	if list, _ := svc.List(ctx, bob, bob); len(list) != 0 {
		t.Errorf("untagged hike still in bob's list")
	}
}

func TestExportOwnedOnly(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{}
	alice, bob := uuid.New(), uuid.New()
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}},
		ownerOnly{friends: map[uuid.UUID]bool{alice: true, bob: true}})

	mine, err := svc.Import(ctx, alice, "mine.gpx", []byte("mine"))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := svc.Import(ctx, bob, "theirs.gpx", []byte("theirs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Tag(ctx, bob, theirs.ID, alice); err != nil {
		t.Fatal(err)
	}

	var got []string
	err = svc.Export(ctx, alice, nil, func(h *domain.Hike, raw []byte) error {
		got = append(got, h.ID.String()+":"+string(raw))
		return nil
	})
	if err != nil || len(got) != 1 || got[0] != mine.ID.String()+":mine" {
		t.Errorf("export = %v, %v", got, err)
	}
}

func TestUpdateNotesAndLabels(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Name: "Old", Segments: twoPoints}}, ownerOnly{})
	alice, bob := uuid.New(), uuid.New()
	h, err := svc.Import(ctx, alice, "a.gpx", nil)
	if err != nil {
		t.Fatal(err)
	}

	notes, labels := "  Windy at the top \n", []string{"Snow ", "with  dog", "snow", "  ", "Alps"}
	got, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Notes: &notes, Labels: &labels})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Old" || got.Notes != "Windy at the top" || !slices.Equal(got.Labels, []string{"alps", "snow", "with dog"}) {
		t.Errorf("updated = name %q, notes %q, labels %q", got.Name, got.Notes, got.Labels)
	}
	if l, _ := svc.Labels(ctx, alice); len(l) != 3 {
		t.Errorf("labels = %q", l)
	}

	none := []string{}
	if got, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Labels: &none}); err != nil || len(got.Labels) != 0 || got.Notes == "" {
		t.Errorf("clear labels = %+v, %v", got, err)
	}

	var ve *domain.ValidationError
	long := strings.Repeat("a", MaxNotesLength+1)
	if _, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Notes: &long}); !errors.As(err, &ve) || ve.Field != "notes" {
		t.Errorf("long notes err = %v", err)
	}
	tooLong := []string{strings.Repeat("é", MaxLabelLength+1)}
	if _, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Labels: &tooLong}); !errors.As(err, &ve) || ve.Field != "labels" {
		t.Errorf("long label err = %v", err)
	}
	many := make([]string, MaxLabels+1)
	for i := range many {
		many[i] = fmt.Sprint("l", i)
	}
	if _, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Labels: &many}); !errors.As(err, &ve) {
		t.Errorf("too many labels err = %v", err)
	}
	if _, err := svc.Update(ctx, bob, h.ID, domain.HikeUpdate{Labels: &labels}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob label err = %v", err)
	}
}

func TestSimilarNeedsAccess(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	alice, bob := uuid.New(), uuid.New()
	a1, _ := svc.Import(ctx, alice, "a.gpx", nil)
	a2, _ := svc.Import(ctx, alice, "b.gpx", nil)
	if got, err := svc.Similar(ctx, alice, a1.ID); err != nil || len(got) != 1 || got[0].ID != a2.ID {
		t.Errorf("similar = %+v, %v", got, err)
	}
	if _, err := svc.Similar(ctx, bob, a1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bob similar err = %v", err)
	}
}

func TestPlanned(t *testing.T) {
	ctx := context.Background()
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	alice := uuid.New()
	h, err := svc.ImportPlanned(ctx, alice, "route.gpx", []byte("gpx"))
	if err != nil || !h.Planned {
		t.Fatalf("planned import = %+v, %v", h, err)
	}
	if string(h.RawGPX) != "route:gpx" {
		t.Errorf("planned raw GPX = %q, want stripped route", h.RawGPX)
	}
	if got, _ := svc.Import(ctx, alice, "walk.gpx", []byte("gpx")); got.Planned || string(got.RawGPX) != "gpx" {
		t.Errorf("regular import = %+v", got)
	}
	if _, err := svc.MarkDone(ctx, uuid.New(), h.ID, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user mark done err = %v", err)
	}
	if got, err := svc.MarkDone(ctx, alice, h.ID, nil); err != nil || got.Planned || string(got.RawGPX) != "route:gpx" {
		t.Errorf("mark done = %+v, %v", got, err)
	}
	var verr *domain.ValidationError
	if _, err := svc.MarkDone(ctx, alice, h.ID, nil); !errors.As(err, &verr) {
		t.Errorf("mark done twice err = %v", err)
	}
}

func TestMarkDoneWithRecording(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	parser := &fakeParser{res: &domain.ParsedTrack{Segments: twoPoints, DistanceM: 1000}}
	svc := NewService(&fakeRepo{}, parser, ownerOnly{})
	alice := uuid.New()
	h, err := svc.ImportPlanned(ctx, alice, "route.gpx", []byte("plan"))
	if err != nil {
		t.Fatal(err)
	}
	notes := "bring water"
	if _, err := svc.Update(ctx, alice, h.ID, domain.HikeUpdate{Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	parser.res = &domain.ParsedTrack{Name: "Garmin", Segments: twoPoints, DistanceM: 1100, StartedAt: &start, DurationS: 3600}
	got, err := svc.MarkDone(ctx, alice, h.ID, []byte("walk"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Planned || string(got.RawGPX) != "walk" || got.DistanceM != 1100 || got.StartedAt == nil || got.DurationS != 3600 {
		t.Errorf("recorded track not applied: %+v", got)
	}
	if got.Name != h.Name || got.Notes != "bring water" {
		t.Errorf("planned details lost: name %q notes %q", got.Name, got.Notes)
	}

	plan, _ := svc.ImportPlanned(ctx, alice, "route.gpx", []byte("plan"))
	parser.err = domain.ErrInvalidGPX
	if _, err := svc.MarkDone(ctx, alice, plan.ID, []byte("bad")); !errors.Is(err, domain.ErrInvalidGPX) {
		t.Errorf("invalid recording err = %v", err)
	}
}

func TestFeedPages(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{}
	alice, bob := uuid.New(), uuid.New()
	t0 := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	for i := range FeedPageSize + 3 {
		repo.hikes = append(repo.hikes, &domain.Hike{ID: uuid.New(), UserID: bob, CreatedAt: t0.Add(-time.Duration(i) * time.Hour)})
	}
	svc := NewService(repo, fakeParser{}, ownerOnly{})
	page, next, err := svc.Feed(ctx, alice, nil)
	if err != nil || len(page) != FeedPageSize || next == nil || !next.At.Equal(page[FeedPageSize-1].CreatedAt) {
		t.Fatalf("first page = %d hikes, next %+v, %v", len(page), next, err)
	}
	page, next, err = svc.Feed(ctx, alice, next)
	if err != nil || len(page) != 3 || next != nil {
		t.Errorf("last page = %d hikes, next %+v, %v", len(page), next, err)
	}
}

func TestCardNeedsAccess(t *testing.T) {
	ctx := context.Background()
	alice := uuid.New()
	svc := NewService(&fakeRepo{}, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	h, _ := svc.Import(ctx, alice, "a.gpx", nil)
	if got, segs, err := svc.Card(ctx, alice, h.ID); err != nil || got.ID != h.ID || len(segs) != 1 {
		t.Errorf("card = %+v, %v, %v", got, segs, err)
	}
	if _, _, err := svc.Card(ctx, uuid.Nil, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("anonymous card err = %v", err)
	}
}

func TestBulkExportAndDelete(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{}
	alice, bob := uuid.New(), uuid.New()
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}},
		ownerOnly{friends: map[uuid.UUID]bool{alice: true, bob: true}})
	var mine []uuid.UUID
	for _, name := range []string{"a", "b", "c"} {
		h, err := svc.Import(ctx, alice, name+".gpx", []byte(name))
		if err != nil {
			t.Fatal(err)
		}
		mine = append(mine, h.ID)
	}
	theirs, err := svc.Import(ctx, bob, "theirs.gpx", []byte("theirs"))
	if err != nil {
		t.Fatal(err)
	}

	var got []uuid.UUID
	collect := func(h *domain.Hike, _ []byte) error { got = append(got, h.ID); return nil }
	if err := svc.Export(ctx, alice, []uuid.UUID{mine[0], mine[2], theirs.ID}, collect); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Errorf("exported %v, want the 2 selected hikes alice owns", got)
	}
	var ve *domain.ValidationError
	if err := svc.Export(ctx, alice, []uuid.UUID{}, collect); !errors.As(err, &ve) {
		t.Errorf("empty selection err = %v", err)
	}

	n, err := svc.DeleteMany(ctx, alice, []uuid.UUID{mine[0], mine[1], theirs.ID})
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v; want 2", n, err)
	}
	if _, err := repo.Find(ctx, theirs.ID); err != nil {
		t.Error("deleted a hike alice does not own")
	}
	if _, err := repo.Find(ctx, mine[2]); err != nil {
		t.Error("deleted an unselected hike")
	}
	if _, err := svc.DeleteMany(ctx, alice, make([]uuid.UUID, MaxBulk+1)); !errors.As(err, &ve) {
		t.Errorf("too many err = %v", err)
	}
}
