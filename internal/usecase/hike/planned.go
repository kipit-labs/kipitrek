package hike

import (
	"context"
	"math"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

const (
	// RouteMaxPoints bounds a planned route told to another app, sketchPoints the drawing of its heights.
	RouteMaxPoints = 1500
	sketchPoints   = 100
	// maxSketched is how many of the hikes of a list come with that drawing: each is a GPX to read.
	maxSketched = 20
)

// PlannedRoute is a hike someone plans, for an app that shows it beside other plans.
type PlannedRoute struct {
	domain.Hike
	// WalkS is the time to walk it at their pace, without breaks.
	WalkS float64
	// Sketch draws its heights, empty when they aren't known; Points is the route, left out of lists.
	Sketch, Points []domain.ProfilePoint
}

// PlannedRoutes are the hikes userID plans.
func (s *Service) PlannedRoutes(ctx context.Context, userID uuid.UUID) ([]PlannedRoute, error) {
	hikes, err := s.Search(ctx, userID, Filter{Planned: true})
	if err != nil {
		return nil, err
	}
	walked, err := s.Pace(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]PlannedRoute, len(hikes))
	for i, h := range hikes {
		out[i] = PlannedRoute{Hike: h, WalkS: walkS(&h, walked)}
		if i >= maxSketched {
			continue
		}
		pts, err := s.routePoints(ctx, userID, h.ID)
		if err != nil {
			return nil, err
		}
		out[i].Sketch = sketch(pts)
	}
	return out, nil
}

// PlannedRoute is one of the hikes userID plans, not found once walked.
func (s *Service) PlannedRoute(ctx context.Context, userID, id uuid.UUID) (PlannedRoute, error) {
	h, err := s.Own(ctx, userID, id)
	if err != nil {
		return PlannedRoute{}, err
	}
	if !h.Planned {
		return PlannedRoute{}, domain.ErrNotFound
	}
	walked, err := s.Pace(ctx, userID)
	if err != nil {
		return PlannedRoute{}, err
	}
	pts, err := s.routePoints(ctx, userID, id)
	if err != nil {
		return PlannedRoute{}, err
	}
	return PlannedRoute{Hike: *h, WalkS: walkS(h, walked), Sketch: sketch(pts), Points: pts}, nil
}

func (s *Service) routePoints(ctx context.Context, userID, id uuid.UUID) ([]domain.ProfilePoint, error) {
	raw, err := s.hikes.GetRawGPX(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	samples, err := s.parser.Samples(raw)
	if err != nil {
		return nil, err
	}
	return BuildProfile(samples, RouteMaxPoints).Points, nil
}

func sketch(pts []domain.ProfilePoint) []domain.ProfilePoint {
	var known []domain.ProfilePoint
	for _, p := range pts {
		if p.Ele != nil {
			known = append(known, p)
		}
	}
	return downsample(known, sketchPoints)
}

// The estimate of web/src/features/hikes/estimate.ts, which shows it in kipitrek: keep the two alike.
const (
	minPersonalS = 3600
	priorS       = 1800
	priorM       = 1000
)

// toblerMS is Tobler's hiking function: an average hiker's speed at a gradient in percent, in m/s.
func toblerMS(gradient int) float64 {
	return 6 * math.Exp(-3.5*math.Abs(float64(gradient)/100+0.05)) / 3.6
}

// walkS is the time to walk h, without breaks, for someone who walked that ground in that time: gradient by gradient
// when its elevation is known, else as flat ground.
func walkS(h *domain.Hike, walked []domain.PaceBucket) float64 {
	var total, average float64
	at := map[int]domain.PaceBucket{}
	for _, b := range walked {
		total += b.MovingS
		average += b.DistanceM / toblerMS(b.Gradient)
		at[b.Gradient] = b
	}
	slower := (total + priorS) / (average + priorS)
	speed := func(gradient int) float64 {
		if total < minPersonalS {
			return toblerMS(gradient)
		}
		b := at[gradient]
		return (b.DistanceM + priorM) / (b.MovingS + priorM/toblerMS(gradient)*slower)
	}
	var known, time float64
	for _, b := range h.Pace {
		known += b.DistanceM
		time += b.DistanceM / speed(b.Gradient)
	}
	if known == 0 {
		return h.DistanceM / speed(0)
	}
	return time / known * h.DistanceM
}
