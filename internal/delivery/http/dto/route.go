package dto

import (
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

// RoutePreview asks for the way between two places, each [lon, lat].
type RoutePreview struct {
	From [2]float64 `json:"from"`
	To   [2]float64 `json:"to"`
}

// RouteLeg is the way: its points are [lon, lat, elevation], the last null when unknown.
type RouteLeg struct {
	Points         [][3]*float64       `json:"points"`
	DistanceM      float64             `json:"distanceM"`
	ElevationGainM float64             `json:"elevationGainM"`
	ElevationLossM float64             `json:"elevationLossM"`
	Pace           []domain.PaceBucket `json:"pace"`
}

func NewRouteLeg(l *hike.RouteLeg) RouteLeg {
	out := RouteLeg{Points: make([][3]*float64, len(l.Points)), DistanceM: l.DistanceM,
		ElevationGainM: l.ElevationGainM, ElevationLossM: l.ElevationLossM, Pace: l.Pace}
	for i := range l.Points {
		p := &l.Points[i]
		out.Points[i] = [3]*float64{&p.Lon, &p.Lat, p.Ele}
	}
	if out.Pace == nil {
		out.Pace = []domain.PaceBucket{}
	}
	return out
}
