package hike

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Order is how Search sorts: ByDate newest first, the others most first.
type Order string

const (
	ByDate      Order = "date"
	ByDistance  Order = "distance"
	ByElevation Order = "elevation"
	ByDuration  Order = "duration"
)

// Filter narrows Search; zero fields narrow nothing.
type Filter struct {
	// From and To bound the start, To excluded: hikes without a date match neither.
	From, To time.Time
	// Label is one of the hike's, Name a part of its name, whatever the case.
	Label, Name                                    string
	MinDistanceM, MaxDistanceM, MinGainM, MaxGainM float64
	Planned                                        bool
	Order                                          Order
}

func (f Filter) match(h *domain.Hike) bool {
	if !f.From.IsZero() && (h.StartedAt == nil || h.StartedAt.Before(f.From)) {
		return false
	}
	if !f.To.IsZero() && (h.StartedAt == nil || !h.StartedAt.Before(f.To)) {
		return false
	}
	if f.Label != "" && !slices.Contains(h.Labels, strings.ToLower(f.Label)) {
		return false
	}
	return h.Planned == f.Planned && strings.Contains(strings.ToLower(h.Name), strings.ToLower(f.Name)) &&
		h.DistanceM >= f.MinDistanceM && (f.MaxDistanceM == 0 || h.DistanceM <= f.MaxDistanceM) &&
		h.ElevationGainM >= f.MinGainM && (f.MaxGainM == 0 || h.ElevationGainM <= f.MaxGainM)
}

// Search returns the hikes userID owns that match f: not those they are only tagged on, which are their owner's.
func (s *Service) Search(ctx context.Context, userID uuid.UUID, f Filter) ([]domain.Hike, error) {
	hikes, err := s.hikes.ListByUser(ctx, userID, userID, social.Visibilities)
	if err != nil {
		return nil, err
	}
	hikes = slices.DeleteFunc(hikes, func(h domain.Hike) bool { return h.UserID != userID || !f.match(&h) })
	most := map[Order]func(h *domain.Hike) float64{
		ByDistance:  func(h *domain.Hike) float64 { return h.DistanceM },
		ByElevation: func(h *domain.Hike) float64 { return h.ElevationGainM },
		ByDuration:  func(h *domain.Hike) float64 { return float64(h.DurationS) },
	}[f.Order]
	if most != nil {
		slices.SortStableFunc(hikes, func(a, b domain.Hike) int { return cmp.Compare(most(&b), most(&a)) })
	}
	return hikes, nil
}

// Own returns one of userID's own hikes.
func (s *Service) Own(ctx context.Context, userID, id uuid.UUID) (*domain.Hike, error) {
	return s.hikes.GetByID(ctx, userID, id)
}

// Totals add hikes up, as the stats page does.
type Totals struct {
	Count            int
	DistanceM, GainM float64
	// TimeS is the moving time where the track has it, else the elapsed one.
	TimeS int64
	// Days are the distinct days with a hike, in UTC.
	Days int
}

func Sum(hikes []domain.Hike) Totals {
	t := Totals{Count: len(hikes)}
	days := map[string]bool{}
	for _, h := range hikes {
		t.DistanceM += h.DistanceM
		t.GainM += h.ElevationGainM
		if h.MovingS != nil {
			t.TimeS += *h.MovingS
		} else {
			t.TimeS += h.DurationS
		}
		if h.StartedAt != nil {
			days[h.StartedAt.UTC().Format(time.DateOnly)] = true
		}
	}
	t.Days = len(days)
	return t
}

// Records are the hikes to beat, nil where no hike has the figure. A tie goes to the hike that set it first.
type Records struct {
	Longest, MostGain, Highest, LongestTime *domain.Hike
	// Fastest are the best times over standard distances, shortest distance first.
	Fastest []Fastest
}

type Fastest struct {
	domain.BestEffort
	Hike *domain.Hike
}

// Best finds the records among hikes, listed newest first.
func Best(hikes []domain.Hike) Records {
	most := func(of func(h *domain.Hike) float64) *domain.Hike {
		var best *domain.Hike
		for i := len(hikes) - 1; i >= 0; i-- {
			if v := of(&hikes[i]); v > 0 && (best == nil || v > of(best)) {
				best = &hikes[i]
			}
		}
		return best
	}
	r := Records{
		Longest:  most(func(h *domain.Hike) float64 { return h.DistanceM }),
		MostGain: most(func(h *domain.Hike) float64 { return h.ElevationGainM }),
		Highest: most(func(h *domain.Hike) float64 {
			if h.MaxEleM == nil {
				return 0
			}
			return *h.MaxEleM
		}),
		LongestTime: most(func(h *domain.Hike) float64 { return float64(h.DurationS) }),
	}
	for i := len(hikes) - 1; i >= 0; i-- {
		for _, e := range hikes[i].BestEfforts {
			at, found := slices.BinarySearchFunc(r.Fastest, e.DistanceM, func(f Fastest, d int) int { return cmp.Compare(f.DistanceM, d) })
			switch {
			case !found:
				r.Fastest = slices.Insert(r.Fastest, at, Fastest{e, &hikes[i]})
			case e.DurationS < r.Fastest[at].DurationS:
				r.Fastest[at] = Fastest{e, &hikes[i]}
			}
		}
	}
	return r
}
