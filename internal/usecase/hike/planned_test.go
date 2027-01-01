package hike

import (
	"math"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// walking is what walking km at each gradient leaves behind, slower times Tobler's.
func walking(slower float64, km map[int]float64) (out []domain.PaceBucket) {
	for g, d := range km {
		out = append(out, domain.PaceBucket{Gradient: g, DistanceM: d * 1000, MovingS: d * 1000 / toblerMS(g) * slower})
	}
	return out
}

// The same cases as estimate.test.ts: both must tell the same time.
func TestWalkS(t *testing.T) {
	steep := domain.Hike{DistanceM: 2000, HikeDerived: domain.HikeDerived{Pace: []domain.PaceBucket{{DistanceM: 500}, {Gradient: 30, DistanceM: 500}}}}
	again := walking(1.3, map[int]float64{-20: 3, 0: 4, 20: 3})
	var took float64
	for _, b := range again {
		took += b.MovingS
	}
	for name, tc := range map[string]struct {
		h      domain.Hike
		walked []domain.PaceBucket
		want   float64
		within float64
	}{
		"flat when its elevation is unknown":  {domain.Hike{DistanceM: 5040}, nil, 3600, 5},
		"nowhere to go":                       {domain.Hike{}, nil, 0, 0},
		"gradient by gradient":                {steep, nil, 1000/toblerMS(0) + 1000/toblerMS(30), 0.01},
		"average without an hour of walking":  {domain.Hike{DistanceM: 5040}, []domain.PaceBucket{{DistanceM: 3000, MovingS: 3000}}, 3600, 5},
		"yours where you walked a lot":        {domain.Hike{DistanceM: 1000}, []domain.PaceBucket{{DistanceM: 100_000, MovingS: 100_000}}, 1000, 20},
		"finds one of yours from the others'": {domain.Hike{DistanceM: 10_000, HikeDerived: domain.HikeDerived{Pace: again}}, walking(1.3, map[int]float64{-20: 8, -10: 10, 0: 15, 10: 10, 20: 8}), took, took * 0.05},
	} {
		if got := walkS(&tc.h, tc.walked); math.Abs(got-tc.want) > tc.within {
			t.Errorf("%s: %.0f s, want %.0f", name, got, tc.want)
		}
	}
}

func TestSketchKeepsTheTop(t *testing.T) {
	pts := BuildProfile(trackOf(false, 0, leg{3000, 20, 1}, leg{3000, -20, 1}), RouteMaxPoints).Points
	got := sketch(append(pts, domain.ProfilePoint{DistM: 6000}))
	top := 0.0
	for _, p := range got {
		top = max(top, *p.Ele)
	}
	if len(got) > sketchPoints+5 || math.Abs(top-1600) > 0.01 {
		t.Errorf("%d points, top %.1f", len(got), top)
	}
	if sketch([]domain.ProfilePoint{{}, {DistM: 5}}) != nil {
		t.Error("drew heights nobody knows")
	}
}
