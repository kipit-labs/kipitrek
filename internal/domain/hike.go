package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
)

// Point is a WGS84 position. Ele is 0 when the source has no elevation.
type Point struct {
	Lon float64
	Lat float64
	Ele float64
}

type Segment []Point

type Bounds struct {
	MinLon, MinLat, MaxLon, MaxLat float64
}

// HikeDerived holds statistics computed from the original GPX. Pointers are
// nil when the track lacks the data (no elevation or no timestamps).
type HikeDerived struct {
	ElevationGainM float64
	ElevationLossM float64
	MinEleM        *float64
	MaxEleM        *float64
	MovingS        *int64
	// BestEfforts are the fastest times over standard distances the hike
	// covers, shortest distance first. Empty without timestamps.
	BestEfforts []BestEffort
	// Pace is the ground the track covers by gradient, steepest descent first. Empty without elevation.
	Pace []PaceBucket
	// Tiles are the zoom-14 map tiles the track passes through.
	Tiles []Tile
}

// TileZoom is the zoom level of explored tiles (about 2.4 km at the equator).
const TileZoom = 14

// Tile is a slippy map tile at TileZoom.
type Tile struct {
	X, Y int
}

// BestEffort is the shortest time a hike took to cover DistanceM.
type BestEffort struct {
	DistanceM int
	DurationS int
}

type Hike struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Name      string
	DistanceM float64
	StartedAt *time.Time
	DurationS int64
	Notes     string
	// Planned hikes are routes not walked yet: they show on the map but
	// count toward no stats, records, tiles, summits or repeated routes.
	Planned bool
	// Labels are the owner's free-form labels, lowercase and sorted.
	Labels []string
	// Visibility caps how far the hike shows, through its owner and its participants alike, "" for no cap (it follows
	// their profiles). The owner sets it, and so does kipitid's profile replacing the owner's, to keep the hike from
	// showing to more people (UserRepository.LinkSubject, People.UpsertUser), which caps it through a participant
	// (User.Visibility in Participants) likewise. Caps only narrow: a hike shows to whoever sees one of its people,
	// as far as that person's visibility and the caps allow.
	Visibility social.Visibility
	HikeDerived
	// DerivedVersion is the version of the code that computed HikeDerived;
	// hikes below the current version are recomputed in the background.
	DerivedVersion int
	// Weather is hourly along the track; empty until fetched in the
	// background, and for hikes without timestamps.
	Weather   []WeatherHour
	Segments  []Segment
	Bounds    Bounds
	RawGPX    []byte
	CreatedAt time.Time
	// Owner is loaded by list and single-hike reads.
	Owner *User
	// Participants are the friends the owner tagged. Loaded by list and single-hike reads.
	Participants []User
}

// FeedCursor marks where a page of the activity feed ended: its last hike's
// sort time (start, else upload) and id.
type FeedCursor struct {
	At time.Time
	ID uuid.UUID
}

// HikeUpdate is a partial update of a hike; nil fields are left unchanged.
type HikeUpdate struct {
	Name    *string
	Notes   *string
	Labels  *[]string
	Planned *bool
	// Visibility is the hike's cap, "" to clear it.
	Visibility *social.Visibility
}

// HikeTrack is a lightweight, possibly simplified geometry for map display.
type HikeTrack struct {
	ID       uuid.UUID
	Name     string
	Segments []Segment
}

type HikeRepository interface {
	Create(ctx context.Context, h *Hike) error
	// ListByUser returns the hikes a user owns or is tagged on that show through them as far as one of shown
	// (Hike.Visibility), to viewer (uuid.Nil signed out): not those whose owner has a block with them, unless both are
	// on the hike. With their participants (ListParticipants) but without geometry or raw GPX, newest first.
	ListByUser(ctx context.Context, viewer, userID uuid.UUID, shown []social.Visibility) ([]Hike, error)
	GetByID(ctx context.Context, userID, id uuid.UUID) (*Hike, error)
	// Find returns a hike whoever owns it, without geometry or raw GPX.
	Find(ctx context.Context, id uuid.UUID) (*Hike, error)
	Delete(ctx context.Context, userID, id uuid.UUID) error
	// DeleteMany deletes those of ids the user owns and returns how many.
	DeleteMany(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (int64, error)
	Update(ctx context.Context, userID, id uuid.UUID, u HikeUpdate) error
	// ListLabels returns the labels on a user's own hikes, most used first.
	ListLabels(ctx context.Context, userID uuid.UUID) ([]string, error)
	GetRawGPX(ctx context.Context, userID, id uuid.UUID) ([]byte, error)
	// GetTrack returns one hike's geometry, simplified with the given tolerance (degrees).
	GetTrack(ctx context.Context, id uuid.UUID, tolerance float64) ([]Segment, error)
	// ListTracks returns geometries of the hikes ListByUser returns,
	// simplified with the given tolerance (degrees).
	ListTracks(ctx context.Context, viewer, userID uuid.UUID, shown []social.Visibility, tolerance float64) ([]HikeTrack, error)
	// ListParticipants returns who is tagged on a hike, but those with a block between them and viewer, unless viewer is
	// on it too.
	ListParticipants(ctx context.Context, viewer, hikeID uuid.UUID) ([]User, error)
	// AddParticipant is a no-op when the user is already tagged.
	AddParticipant(ctx context.Context, hikeID, userID uuid.UUID, at time.Time) error
	RemoveParticipant(ctx context.Context, hikeID, userID uuid.UUID) error
	// ListOutdated returns up to limit hikes whose derived data is below
	// version, with only their ID and raw GPX loaded.
	ListOutdated(ctx context.Context, version, limit int) ([]Hike, error)
	SaveDerived(ctx context.Context, id uuid.UUID, d HikeDerived, version int) error
	// ReplaceTrack swaps a planned hike's track for the one in h, walked:
	// geometry, stats, derived data and raw GPX change and it is no longer planned.
	ReplaceTrack(ctx context.Context, userID, id uuid.UUID, h *Hike) error
	// ListSimilar returns the done hikes userID owns or is tagged on, other than
	// hikeID, whose track follows hikeID's within maxDeviationM meters (either
	// direction), without geometry or raw GPX, newest first.
	ListSimilar(ctx context.Context, userID, hikeID uuid.UUID, maxDeviationM float64) ([]Hike, error)
	// FindDuplicate returns a hike userID owns or is tagged on that h, not stored yet, repeats, ErrNotFound for none:
	// planned like h, its track within maxDeviationM meters of h's, and unless planned, started within startWithin of
	// h (when either has no start, of about the same length).
	FindDuplicate(ctx context.Context, userID uuid.UUID, h *Hike, startWithin time.Duration, maxDeviationM float64) (*Hike, error)
	// ListFeed returns up to limit done hikes, newest first and after `after`
	// when set, that friends whose visibility allows it own, but those capped
	// private through them, or that userID was tagged on by someone else.
	// Loaded like ListByUser.
	ListFeed(ctx context.Context, userID uuid.UUID, after *FeedCursor, limit int) ([]Hike, error)
	// SumPace adds up the pace of the done, timed hikes a user owns or is tagged on.
	SumPace(ctx context.Context, userID uuid.UUID) ([]PaceBucket, error)
	// ListTiles returns the tiles of each done hike a user owns or is tagged on, by hike.
	ListTiles(ctx context.Context, userID uuid.UUID) (map[uuid.UUID][]Tile, error)
}
