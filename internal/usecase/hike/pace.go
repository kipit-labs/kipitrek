package hike

import (
	"context"
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

const (
	// paceWindowM is the stretch of track one gradient is measured over: short enough to follow the slope, long enough
	// for a few meters of elevation noise not to fake one.
	paceWindowM = 100
	// minPaceWindowM is the shortest: what is left at the end of a segment counts with the stretch before it.
	minPaceWindowM = 50
)

// paceBuckets sorts a track's ground by gradient, with the time spent moving on it. A track without times counts all
// its ground, without elevation none.
func paceBuckets(pts []domain.ProfilePoint, timed bool) []domain.PaceBucket {
	buckets := map[int]*domain.PaceBucket{}
	add := func(gradient int, dist, moving float64) {
		b := buckets[gradient]
		if b == nil {
			b = &domain.PaceBucket{Gradient: gradient}
			buckets[gradient] = b
		}
		b.DistanceM += dist
		b.MovingS += moving
	}
	idx, ele := smoothedEle(pts)
	last := 0 // the gradient of the stretch before
	var length, climb, dist, moving float64
	for k := 1; k < len(idx); k++ {
		a, b := pts[idx[k-1]], pts[idx[k]]
		if a.Segment == b.Segment {
			dd := b.DistM - a.DistM
			length += dd
			climb += ele[k] - ele[k-1]
			if !timed {
				dist += dd
			} else if dt := movingTime(a, b); dt > 0 {
				dist += dd
				moving += dt
			}
		}
		ends := k == len(idx)-1 || pts[idx[k+1]].Segment != b.Segment
		if length < paceWindowM && !ends {
			continue
		}
		if length >= minPaceWindowM {
			g := int(math.Round(climb/length*100/domain.PaceStep)) * domain.PaceStep
			last = max(-domain.MaxPaceGradient, min(domain.MaxPaceGradient, g))
		}
		if dist > 0 {
			add(last, dist, moving)
		}
		length, climb, dist, moving = 0, 0, 0, 0
		if ends {
			last = 0
		}
	}
	out := make([]domain.PaceBucket, 0, len(buckets))
	for _, b := range buckets {
		b.DistanceM, b.MovingS = math.Round(b.DistanceM), math.Round(b.MovingS)
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b domain.PaceBucket) int { return a.Gradient - b.Gradient })
	return out
}

// Pace returns the ground userID walked, on their own hikes and those they are tagged on, by gradient, and the time it
// took.
func (s *Service) Pace(ctx context.Context, userID uuid.UUID) ([]domain.PaceBucket, error) {
	return s.hikes.SumPace(ctx, userID)
}
