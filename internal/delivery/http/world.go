package http

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/client"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

// The routes other kipit apps call, server to server, as a person: a pass kipitid signed for them is the credential
// (client.VerifyPass), a session is none. They read the hikes that person plans, and
// those they recorded (world_walks.go).
const (
	// worldApp says which app this is, to one that knows only its client id, which the operator picked.
	worldApp   = "GET /api/world/v1/app"
	worldHikes = "GET /api/world/v1/hikes"
	worldHike  = "GET /api/world/v1/hikes/{id}"
)

var worldRoutes = []string{worldApp, worldHikes, worldHike, worldWalks, worldWalk}

// plannedHike is a hike someone plans. Near is the middle of where it goes, [lon, lat], for the sun there. Profile is [distance, height] in meters, Track its segments as [lon, lat] or
// [lon, lat, height].
type plannedHike struct {
	ID             uuid.UUID     `json:"id"`
	Name           string        `json:"name"`
	DistanceM      float64       `json:"distanceM"`
	ElevationGainM float64       `json:"elevationGainM"`
	ElevationLossM float64       `json:"elevationLossM"`
	MaxEleM        *float64      `json:"maxEleM,omitempty"`
	WalkS          float64       `json:"walkS"`
	Near           [2]float64    `json:"near"`
	Profile        [][2]float64  `json:"profile,omitempty"`
	Track          [][][]float64 `json:"track,omitempty"`
}

func (a *api) mountWorld(handle func(string, http.HandlerFunc)) {
	handle(worldApp, func(w http.ResponseWriter, _ *http.Request) { answer(w, map[string]string{"app": "kipitrek"}) })
	handle(worldHikes, a.asPerson(func(w http.ResponseWriter, r *http.Request, user uuid.UUID) error {
		routes, err := a.d.Planned.PlannedRoutes(r.Context(), user)
		if err != nil {
			return err
		}
		out := make([]plannedHike, len(routes))
		for i, p := range routes {
			out[i] = toPlanned(p)
		}
		answer(w, out)
		return nil
	}))
	handle(worldHike, a.asPerson(func(w http.ResponseWriter, r *http.Request, user uuid.UUID) error {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			return domain.ErrNotFound
		}
		p, err := a.d.Planned.PlannedRoute(r.Context(), user, id)
		if err != nil {
			return err
		}
		answer(w, toPlanned(p))
		return nil
	}))
	a.mountWorldWalks(handle)
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v) // the caller went away
}

// asPerson serves h as the person of the request's pass.
func (a *api) asPerson(h func(w http.ResponseWriter, r *http.Request, user uuid.UUID) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := a.passHolder(r)
		if err == nil {
			err = h(w, r, id)
		}
		if err != nil {
			handler.WriteError(w, r, err)
		}
	}
}

// passHolder is the account here of the person of r's pass. One banned, or with none here, is signed out.
func (a *api) passHolder(r *http.Request) (uuid.UUID, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return uuid.Nil, domain.ErrUnauthorized
	}
	p, err := a.oidc.VerifyPass(r.Context(), token)
	if errors.Is(err, client.ErrRefused) {
		return uuid.Nil, domain.ErrUnauthorized
	}
	if err != nil {
		return uuid.Nil, err
	}
	u, err := a.d.Person(r.Context(), p.Subject)
	if errors.Is(err, accounts.ErrNotFound) || err == nil && (u.BannedAt != nil || u.KipitidBanned) {
		return uuid.Nil, domain.ErrUnauthorized
	}
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(u.ID)
}

func toPlanned(p hike.PlannedRoute) plannedHike {
	out := plannedHike{ID: p.ID, Name: p.Name, DistanceM: p.DistanceM, ElevationGainM: p.ElevationGainM,
		ElevationLossM: p.ElevationLossM, MaxEleM: p.MaxEleM, WalkS: math.Round(p.WalkS),
		Near: [2]float64{round((p.Bounds.MinLon+p.Bounds.MaxLon)/2, 1e5), round((p.Bounds.MinLat+p.Bounds.MaxLat)/2, 1e5)}}
	for _, pt := range p.Sketch {
		out.Profile = append(out.Profile, [2]float64{math.Round(pt.DistM), math.Round(*pt.Ele)})
	}
	for i, pt := range p.Points {
		if i == 0 || pt.Segment != p.Points[i-1].Segment {
			out.Track = append(out.Track, nil)
		}
		at := []float64{round(pt.Lon, 1e5), round(pt.Lat, 1e5)} // a meter
		if pt.Ele != nil {
			at = append(at, round(*pt.Ele, 10))
		}
		last := len(out.Track) - 1
		out.Track[last] = append(out.Track[last], at)
	}
	return out
}

func round(v, per float64) float64 { return math.Round(v*per) / per }
