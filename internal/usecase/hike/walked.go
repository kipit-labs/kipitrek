package hike

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Walk is a hike someone recorded, for an app that says where they were at a time.
type Walk struct {
	domain.Hike
	// Points is the track, those with a time alone; left out of lists.
	Points []domain.ProfilePoint
}

// Walks are the hikes userID recorded that started from from until to.
func (s *Service) Walks(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]Walk, error) {
	hikes, err := s.Search(ctx, userID, Filter{From: from, To: to})
	out := make([]Walk, len(hikes))
	for i, h := range hikes {
		out[i] = Walk{Hike: h}
	}
	return out, err
}

// Walk is one of the hikes userID recorded, not found when it is only planned or has no times.
func (s *Service) Walk(ctx context.Context, userID, id uuid.UUID) (Walk, error) {
	h, err := s.Own(ctx, userID, id)
	if err != nil {
		return Walk{}, err
	}
	if h.Planned || h.StartedAt == nil {
		return Walk{}, domain.ErrNotFound
	}
	pts, err := s.routePoints(ctx, userID, id)
	if err != nil {
		return Walk{}, err
	}
	pts = slices.DeleteFunc(pts, func(p domain.ProfilePoint) bool { return p.ElapsedS == nil })
	if len(pts) < 2 {
		return Walk{}, domain.ErrNotFound
	}
	return Walk{Hike: *h, Points: pts}, nil
}
