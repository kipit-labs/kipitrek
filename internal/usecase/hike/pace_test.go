package hike

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// leg is a stretch of a synthetic track: north along a slope at a speed, 0 m/s for a stop of a minute.
type leg struct {
	meters   float64
	gradient float64 // percent
	speed    float64 // m/s
}

const degPerM = 1 / 111194.93 // of latitude, on haversine's sphere

// trackOf walks legs with a fix every 5 m, or every 10 s of a stop. noise is the elevation's error, in meters either way.
func trackOf(timed bool, noise float64, legs ...leg) []domain.Sample {
	rnd := rand.New(rand.NewPCG(1, 2))
	at := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	lat, ele := 45.0, 1000.0
	var out []domain.Sample
	fix := func() {
		s := domain.Sample{Lon: 6, Lat: lat, Ele: f64(ele + (rnd.Float64()*2-1)*noise)}
		if timed {
			t := at
			s.Time = &t
		}
		out = append(out, s)
	}
	fix()
	for _, l := range legs {
		if l.speed == 0 {
			for range 6 {
				at = at.Add(10 * time.Second)
				fix()
			}
			continue
		}
		for range int(l.meters / 5) {
			lat += 5 * degPerM
			ele += 5 * l.gradient / 100
			at = at.Add(time.Duration(5 / l.speed * float64(time.Second)))
			fix()
		}
	}
	return out
}

func paceOf(samples []domain.Sample) []domain.PaceBucket {
	return derive(&domain.ParsedTrack{}, samples).Pace
}

func TestPaceBuckets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		samples []domain.Sample
		want    []domain.PaceBucket
	}{
		{"flat, then up, then down", trackOf(true, 0, leg{500, 0, 1.25}, leg{500, 20, 0.5}, leg{500, -10, 1}),
			[]domain.PaceBucket{{Gradient: -10, DistanceM: 500, MovingS: 500}, {Gradient: 0, DistanceM: 500, MovingS: 400}, {Gradient: 20, DistanceM: 500, MovingS: 1000}}},
		{"stops don't count", trackOf(true, 0, leg{250, 0, 1}, leg{}, leg{250, 0, 1}),
			[]domain.PaceBucket{{Gradient: 0, DistanceM: 500, MovingS: 500}}},
		{"too fast to be true doesn't count", trackOf(true, 0, leg{500, 0, 1}, leg{500, 0, 20}),
			[]domain.PaceBucket{{Gradient: 0, DistanceM: 500, MovingS: 500}}},
		{"a route without times counts its ground", trackOf(false, 0, leg{500, 10, 1}),
			[]domain.PaceBucket{{Gradient: 10, DistanceM: 500}}},
		{"steeper than the last bucket", trackOf(false, 0, leg{500, 70, 1}), []domain.PaceBucket{{Gradient: 40, DistanceM: 500}}},
		{"what is left at the end", trackOf(false, 0, leg{530, 10, 1}), []domain.PaceBucket{{Gradient: 10, DistanceM: 530}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := paceOf(tc.samples)
			like := func(a, b domain.PaceBucket) bool {
				return a.Gradient == b.Gradient && near(a.DistanceM, b.DistanceM, 15) && near(a.MovingS, b.MovingS, 25)
			}
			if !slices.EqualFunc(got, tc.want, like) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A few meters of elevation noise keep flat ground within a bucket of flat.
func TestPaceBucketsNoise(t *testing.T) {
	for _, b := range paceOf(trackOf(true, 3, leg{5000, 0, 1})) {
		if b.Gradient < -domain.PaceStep || b.Gradient > domain.PaceStep {
			t.Errorf("%g m of flat ground at %d%%", b.DistanceM, b.Gradient)
		}
	}
}

func TestPaceNeedsElevation(t *testing.T) {
	s := trackOf(true, 0, leg{500, 0, 1})
	for i := range s {
		s[i].Ele = nil
	}
	if got := paceOf(s); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

// The elevation gain stored with a hike is the one its page shows, whatever the file's parser counts.
func TestDeriveGainMatchesProfile(t *testing.T) {
	samples := trackOf(true, 2, leg{1000, 10, 1}, leg{500, -10, 1})
	d := derive(&domain.ParsedTrack{ElevationGainM: 999, ElevationLossM: 999}, samples)
	s := BuildProfile(samples, 0).Summary
	if !near(d.ElevationGainM, s.ElevationGainM, 0.1) || !near(d.ElevationLossM, s.ElevationLossM, 0.1) {
		t.Errorf("stored +%v −%v, the page says +%v −%v", d.ElevationGainM, d.ElevationLossM, s.ElevationGainM, s.ElevationLossM)
	}
}
