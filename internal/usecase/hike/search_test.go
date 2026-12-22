package hike

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func TestSearch(t *testing.T) {
	me, friend := uuid.New(), uuid.New()
	day := func(d int) *time.Time { at := time.Date(2026, 7, d, 8, 0, 0, 0, time.UTC); return &at }
	repo := &fakeRepo{hikes: []*domain.Hike{ // newest first, as the repository lists them
		{ID: uuid.New(), UserID: me, Name: "Lac Blanc", DistanceM: 12000, HikeDerived: domain.HikeDerived{ElevationGainM: 900}, StartedAt: day(20), DurationS: 100, Labels: []string{"snow"}},
		{ID: uuid.New(), UserID: friend, Name: "Tagged", DistanceM: 50000, StartedAt: day(15)},
		{ID: uuid.New(), UserID: me, Name: "Crêtes", DistanceM: 20000, HikeDerived: domain.HikeDerived{ElevationGainM: 300}, StartedAt: day(10), DurationS: 300},
		{ID: uuid.New(), UserID: me, Name: "Undated lac", DistanceM: 5000, HikeDerived: domain.HikeDerived{ElevationGainM: 100}},
		{ID: uuid.New(), UserID: me, Name: "Someday", DistanceM: 30000, Planned: true},
	}}
	_ = repo.AddParticipant(context.Background(), repo.hikes[1].ID, me, time.Now())
	svc := NewService(repo, fakeParser{}, ownerOnly{})
	for name, c := range map[string]struct {
		f    Filter
		want []string
	}{
		"all done":            {Filter{}, []string{"Lac Blanc", "Crêtes", "Undated lac"}},
		"planned":             {Filter{Planned: true}, []string{"Someday"}},
		"from its start":      {Filter{From: *day(20)}, []string{"Lac Blanc"}},
		"to is excluded":      {Filter{To: *day(20)}, []string{"Crêtes"}},
		"label, any case":     {Filter{Label: "Snow"}, []string{"Lac Blanc"}},
		"name, any case":      {Filter{Name: "LAC"}, []string{"Lac Blanc", "Undated lac"}},
		"distance, inclusive": {Filter{MinDistanceM: 12000, MaxDistanceM: 20000}, []string{"Lac Blanc", "Crêtes"}},
		"gain":                {Filter{MinGainM: 200, MaxGainM: 500}, []string{"Crêtes"}},
		"longest first":       {Filter{Order: ByDistance}, []string{"Crêtes", "Lac Blanc", "Undated lac"}},
		"most gain first":     {Filter{Order: ByElevation}, []string{"Lac Blanc", "Crêtes", "Undated lac"}},
		"longest time first":  {Filter{Order: ByDuration}, []string{"Crêtes", "Lac Blanc", "Undated lac"}},
	} {
		got, err := svc.Search(context.Background(), me, c.f)
		var names []string
		for _, h := range got {
			names = append(names, h.Name)
		}
		if err != nil || !slices.Equal(names, c.want) {
			t.Errorf("%s: %v, %v; want %v", name, names, err, c.want)
		}
	}
}

func TestSumAndBest(t *testing.T) {
	at := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	later := at.Add(3 * time.Hour)
	moving, high, low := int64(50), 2000.0, -3.0
	hikes := []domain.Hike{ // newest first
		{Name: "new", DistanceM: 10, StartedAt: &later, DurationS: 100, HikeDerived: domain.HikeDerived{ElevationGainM: 5, MovingS: &moving, MaxEleM: &low,
			BestEfforts: []domain.BestEffort{{DistanceM: 1000, DurationS: 600}, {DistanceM: 5000, DurationS: 4000}}}},
		{Name: "old", DistanceM: 10, StartedAt: &at, DurationS: 80, HikeDerived: domain.HikeDerived{MaxEleM: &high,
			BestEfforts: []domain.BestEffort{{DistanceM: 1000, DurationS: 600}, {DistanceM: 5000, DurationS: 5000}}}},
		{Name: "undated", DistanceM: 1},
	}
	if got := Sum(hikes); got != (Totals{Count: 3, DistanceM: 21, GainM: 5, TimeS: 130, Days: 1}) {
		t.Errorf("Sum = %+v", got)
	}
	r := Best(hikes)
	if r.Longest.Name != "old" || r.MostGain.Name != "new" || r.Highest.Name != "old" || r.LongestTime.Name != "new" {
		t.Errorf("Best = %s, %s, %s, %s", r.Longest.Name, r.MostGain.Name, r.Highest.Name, r.LongestTime.Name)
	}
	if len(r.Fastest) != 2 || r.Fastest[0].Hike.Name != "old" || r.Fastest[1].Hike.Name != "new" || r.Fastest[1].DurationS != 4000 {
		t.Errorf("Fastest = %+v", r.Fastest)
	}
	if none := Best(nil); none.Longest != nil || none.Fastest != nil {
		t.Errorf("Best of none = %+v", none)
	}
}
