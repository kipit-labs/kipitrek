package hike

import (
	"context"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// MaxRouteLegM is how far apart two points of a planned route may be: a router searches longer for a longer way.
const MaxRouteLegM = 50_000

// Router finds the way to walk between two places, along paths.
type Router interface {
	// Route returns domain.ErrNoRoute when no path leads there, domain.ErrRouterUnavailable when it can't tell.
	Route(ctx context.Context, from, to domain.Point) ([]domain.Sample, error)
}

// RouteLeg is the way from one point of a planned route to the next, with the figures its hike would have.
type RouteLeg struct {
	Points         []domain.Sample
	DistanceM      float64
	ElevationGainM float64
	ElevationLossM float64
	Pace           []domain.PaceBucket
}

// Planner draws planned routes along paths.
type Planner struct {
	router Router
}

func NewPlanner(router Router) *Planner { return &Planner{router: router} }

// Leg returns the way from one point to the next.
func (p *Planner) Leg(ctx context.Context, from, to domain.Point) (*RouteLeg, error) {
	for _, at := range []domain.Point{from, to} {
		if at.Lat < -90 || at.Lat > 90 || at.Lon < -180 || at.Lon > 180 {
			return nil, &domain.ValidationError{Field: "to", Message: "no such place", Code: "invalid_body"}
		}
	}
	if haversine(from.Lat, from.Lon, to.Lat, to.Lon) > MaxRouteLegM {
		return nil, &domain.ValidationError{Field: "to", Message: "the points are too far apart", Code: "leg_too_long",
			Params: map[string]any{"max": MaxRouteLegM / 1000}}
	}
	samples, err := p.router.Route(ctx, from, to)
	if err != nil {
		return nil, err
	}
	d := derive(&domain.ParsedTrack{}, samples)
	return &RouteLeg{Points: samples, DistanceM: BuildProfile(samples, 0).Summary.DistanceM,
		ElevationGainM: d.ElevationGainM, ElevationLossM: d.ElevationLossM, Pace: d.Pace}, nil
}
