package http

import (
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

const (
	worldWalks = "GET /api/world/v1/walks"
	worldWalk  = "GET /api/world/v1/walks/{id}"
)

// walkedHike is a hike someone recorded. Track is its segments, each point as [lon, lat, seconds since StartedAt, meters
// from the start].
type walkedHike struct {
	ID             uuid.UUID      `json:"id"`
	Name           string         `json:"name"`
	StartedAt      time.Time      `json:"startedAt"`
	DurationS      int64          `json:"durationS"`
	DistanceM      float64        `json:"distanceM"`
	ElevationGainM float64        `json:"elevationGainM"`
	Track          [][][4]float64 `json:"track,omitempty"`
}

func (a *api) mountWorldWalks(handle func(string, http.HandlerFunc)) {
	// Both bounds are asked for: another app gets the walks of a few days, not someone's whole past.
	handle(worldWalks, a.asPerson(func(w http.ResponseWriter, r *http.Request, user uuid.UUID) error {
		from, err := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
		to, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
		if err != nil || err2 != nil {
			return &domain.ValidationError{Field: "from", Message: "from and to are two times, like 2027-06-11T00:00:00Z", Code: "invalid_body"}
		}
		walks, err := a.d.Planned.Walks(r.Context(), user, from, to)
		if err != nil {
			return err
		}
		out := make([]walkedHike, len(walks))
		for i, h := range walks {
			out[i] = toWalked(h)
		}
		answer(w, out)
		return nil
	}))
	handle(worldWalk, a.asPerson(func(w http.ResponseWriter, r *http.Request, user uuid.UUID) error {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			return domain.ErrNotFound
		}
		h, err := a.d.Planned.Walk(r.Context(), user, id)
		if err != nil {
			return err
		}
		answer(w, toWalked(h))
		return nil
	}))
}

func toWalked(h hike.Walk) walkedHike {
	out := walkedHike{ID: h.ID, Name: h.Name, StartedAt: h.StartedAt.UTC(), DurationS: h.DurationS, DistanceM: h.DistanceM, ElevationGainM: h.ElevationGainM}
	for i, p := range h.Points {
		if i == 0 || p.Segment != h.Points[i-1].Segment {
			out.Track = append(out.Track, nil)
		}
		last := len(out.Track) - 1
		out.Track[last] = append(out.Track[last], [4]float64{round(p.Lon, 1e5), round(p.Lat, 1e5), p.Time.Sub(*h.StartedAt).Seconds(), math.Round(p.DistM)})
	}
	return out
}
