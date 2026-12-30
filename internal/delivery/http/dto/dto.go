package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// PublicUser is what other users get to see of someone: never their email.
type PublicUser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Joined is false for a person of kipitid's world not on kipitrek (yet).
	Joined bool `json:"joined"`
	// Picture is the version of their picture (GET /api/social/people/{id}/picture?v=), left out without one.
	Picture string `json:"picture,omitempty"`
	// AvatarID is what their generated avatar is drawn from (domain.User.AvatarID), left out to draw it from ID.
	AvatarID  string    `json:"avatarId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewPublicUser(u *domain.User) PublicUser {
	return PublicUser{
		ID:        u.ID,
		Name:      u.Name,
		Joined:    u.Joined(),
		Picture:   u.Picture,
		AvatarID:  u.AvatarID,
		CreatedAt: u.CreatedAt,
	}
}

func NewPublicUsers(us []domain.User) []PublicUser {
	out := make([]PublicUser, len(us))
	for i := range us {
		out[i] = NewPublicUser(&us[i])
	}
	return out
}

type Error struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
	// Code tells apart errors the client reacts to, e.g. "banned".
	Code string `json:"code,omitempty"`
	// Reason is why an admin banned the account.
	Reason string `json:"reason,omitempty"`
	// Params fill in the message for Code, e.g. a length limit.
	Params map[string]any `json:"params,omitempty"`
}

type Hike struct {
	ID             string       `json:"id"`
	UserID         string       `json:"userId"`
	Name           string       `json:"name"`
	DistanceM      float64      `json:"distanceM"`
	ElevationGainM float64      `json:"elevationGainM"`
	StartedAt      *time.Time   `json:"startedAt"`
	DurationS      int64        `json:"durationS"`
	Notes          string       `json:"notes"`
	Planned        bool         `json:"planned"`
	Labels         []string     `json:"labels"`
	ElevationLossM float64      `json:"elevationLossM"`
	MinEleM        *float64     `json:"minEleM"`
	MaxEleM        *float64     `json:"maxEleM"`
	MovingS        *int64       `json:"movingS"`
	BestEfforts    []BestEffort `json:"bestEfforts"`
	// Weather is null until fetched, and for hikes without timestamps.
	Weather *WeatherSummary `json:"weather"`
	// WeatherHours is set on single-hike reads.
	WeatherHours []domain.WeatherHour `json:"weatherHours,omitempty"`
	// Bounds is [minLon, minLat, maxLon, maxLat].
	Bounds [4]float64 `json:"bounds"`
	// Pace is the ground a planned route covers by gradient, to estimate how long it takes.
	Pace      []domain.PaceBucket `json:"pace,omitempty"`
	CreatedAt time.Time           `json:"createdAt"`
	// Owner is omitted on hikes just created by an upload.
	Owner *PublicUser `json:"owner,omitempty"`
	// Participants is omitted on hikes just created by an upload.
	Participants []PublicUser `json:"participants,omitempty"`
	// Visibility is the hike's own, "" when it follows the profile; set for its owner, on single-hike reads.
	Visibility *social.Visibility `json:"visibility,omitempty"`
	// Interactions is set on single-hike reads and the activity feed.
	Interactions *social.Counts `json:"interactions,omitempty"`
}

func NewHike(h *domain.Hike) Hike {
	var owner *PublicUser
	if h.Owner != nil {
		o := NewPublicUser(h.Owner)
		owner = &o
	}
	labels := h.Labels
	if labels == nil {
		labels = []string{}
	}
	var pace []domain.PaceBucket
	if h.Planned {
		pace = h.Pace
	}
	return Hike{
		Pace:           pace,
		Owner:          owner,
		ID:             h.ID.String(),
		UserID:         h.UserID.String(),
		Name:           h.Name,
		DistanceM:      h.DistanceM,
		ElevationGainM: h.ElevationGainM,
		StartedAt:      h.StartedAt,
		DurationS:      h.DurationS,
		Notes:          h.Notes,
		Planned:        h.Planned,
		Labels:         labels,
		ElevationLossM: h.ElevationLossM,
		MinEleM:        h.MinEleM,
		MaxEleM:        h.MaxEleM,
		MovingS:        h.MovingS,
		BestEfforts:    NewBestEfforts(h.BestEfforts),
		Weather:        newWeatherSummary(h.Weather),
		Bounds:         [4]float64{h.Bounds.MinLon, h.Bounds.MinLat, h.Bounds.MaxLon, h.Bounds.MaxLat},
		CreatedAt:      h.CreatedAt,
		Participants:   NewPublicUsers(h.Participants),
	}
}

type WeatherSummary struct {
	MinTempC   float64 `json:"minTempC"`
	MaxTempC   float64 `json:"maxTempC"`
	PrecipMM   float64 `json:"precipMM"`
	SnowCM     float64 `json:"snowCM"`
	MaxWindKmh float64 `json:"maxWindKmh"`
	MaxGustKmh float64 `json:"maxGustKmh"`
	Code       int     `json:"code"`
}

func newWeatherSummary(hours []domain.WeatherHour) *WeatherSummary {
	s := domain.SummarizeWeather(hours)
	if s == nil {
		return nil
	}
	w := WeatherSummary(*s)
	return &w
}

type BestEffort struct {
	DistanceM int `json:"distanceM"`
	DurationS int `json:"durationS"`
}

func NewBestEfforts(efforts []domain.BestEffort) []BestEffort {
	out := make([]BestEffort, len(efforts))
	for i, e := range efforts {
		out[i] = BestEffort{DistanceM: e.DistanceM, DurationS: e.DurationS}
	}
	return out
}

// HikeTiles lists the zoom-14 tiles of each hike as [x, y] pairs.
type HikeTiles struct {
	Zoom  int                 `json:"zoom"`
	Hikes map[string][][2]int `json:"hikes"`
}

func NewHikeTiles(tiles map[uuid.UUID][]domain.Tile) HikeTiles {
	out := HikeTiles{Zoom: domain.TileZoom, Hikes: make(map[string][][2]int, len(tiles))}
	for id, ts := range tiles {
		xy := make([][2]int, len(ts))
		for i, t := range ts {
			xy[i] = [2]int{t.X, t.Y}
		}
		out.Hikes[id.String()] = xy
	}
	return out
}

// HikeIDs names hikes for a bulk action.
type HikeIDs struct {
	IDs []string `json:"ids"`
}

type Deleted struct {
	Deleted int64 `json:"deleted"`
}

// UpdateHike is a partial update; nil fields are left unchanged.
type UpdateHike struct {
	Name   *string   `json:"name"`
	Notes  *string   `json:"notes"`
	Labels *[]string `json:"labels"`
	// Visibility caps who sees the hike; "" follows the profile.
	Visibility *social.Visibility `json:"visibility"`
}

type HikeRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type UploadResult struct {
	Filename string `json:"filename"`
	Hike     *Hike  `json:"hike,omitempty"`
	// Duplicate is the user's hike the file repeats, for code "duplicate".
	Duplicate *HikeRef `json:"duplicate,omitempty"`
	Error     string   `json:"error,omitempty"`
	// Code and Params are set with Error, as in dto.Error.
	Code   string         `json:"code,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// GeoJSON FeatureCollection of MultiLineStrings.
type FeatureCollection struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

type Feature struct {
	Type       string            `json:"type"`
	ID         string            `json:"id"`
	Geometry   MultiLineString   `json:"geometry"`
	Properties FeatureProperties `json:"properties"`
}

type MultiLineString struct {
	Type        string         `json:"type"`
	Coordinates [][][2]float64 `json:"coordinates"`
}

type FeatureProperties struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func NewFeatureCollection(tracks []domain.HikeTrack) FeatureCollection {
	fc := FeatureCollection{Type: "FeatureCollection", Features: make([]Feature, 0, len(tracks))}
	for _, t := range tracks {
		coords := make([][][2]float64, 0, len(t.Segments))
		for _, seg := range t.Segments {
			line := make([][2]float64, len(seg))
			for i, p := range seg {
				line[i] = [2]float64{p.Lon, p.Lat}
			}
			coords = append(coords, line)
		}
		id := t.ID.String()
		fc.Features = append(fc.Features, Feature{
			Type:       "Feature",
			ID:         id,
			Geometry:   MultiLineString{Type: "MultiLineString", Coordinates: coords},
			Properties: FeatureProperties{ID: id, Name: t.Name},
		})
	}
	return fc
}
