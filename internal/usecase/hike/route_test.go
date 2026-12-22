package hike

import (
	"context"
	"errors"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

type fakeRouter struct {
	samples []domain.Sample
	err     error
	asked   int
}

func (f *fakeRouter) Route(context.Context, domain.Point, domain.Point) ([]domain.Sample, error) {
	f.asked++
	return f.samples, f.err
}

func TestPlannerLeg(t *testing.T) {
	r := &fakeRouter{samples: trackOf(false, 0, leg{500, 10, 1}, leg{500, -10, 1})}
	l, err := NewPlanner(r).Leg(context.Background(), domain.Point{Lon: 6, Lat: 45}, domain.Point{Lon: 6, Lat: 45.01})
	if err != nil {
		t.Fatal(err)
	}
	if !near(l.DistanceM, 1000, 1) || !near(l.ElevationGainM, 50, 1) || !near(l.ElevationLossM, 50, 1) || len(l.Points) != len(r.samples) || len(l.Pace) != 2 {
		t.Errorf("leg = %+v", l)
	}
	r.err = domain.ErrNoRoute
	if _, err := NewPlanner(r).Leg(context.Background(), domain.Point{}, domain.Point{}); !errors.Is(err, domain.ErrNoRoute) {
		t.Errorf("no route: %v", err)
	}
}

func TestPlannerRefusesBeforeAsking(t *testing.T) {
	r := &fakeRouter{}
	for name, to := range map[string]domain.Point{"off the globe": {Lon: 6, Lat: 91}, "too far": {Lon: 6, Lat: 46}} {
		var ve *domain.ValidationError
		if _, err := NewPlanner(r).Leg(context.Background(), domain.Point{Lon: 6, Lat: 45}, to); !errors.As(err, &ve) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r.asked != 0 {
		t.Error("the router was asked")
	}
}
