package postgres

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

type UserModel struct {
	ID uuid.UUID `gorm:"type:uuid;primaryKey"`
	// Email is NULL for a person of kipitid's world who hasn't signed in here yet.
	Email        *string `gorm:"uniqueIndex"`
	Name         string  `gorm:"not null;default:''"`
	PasswordHash string  `gorm:"not null"`
	// Visibility is the one in force. KipitidVisibility is the last kipitid gave, NULL until its first sync after a link.
	Visibility        string `gorm:"not null;default:private"`
	KipitidVisibility *string
	// LinkVisibility is what the person whose place the account took showed at kipitid, until the link is settled.
	LinkVisibility *string
	// VisibilityFrom is whose choice Visibility is (domain.User).
	VisibilityFrom string `gorm:"not null;default:kipitid"`
	Language       string `gorm:"not null;default:''"`
	// EmailVerifiedAt is nil until the email is verified.
	EmailVerifiedAt *time.Time
	BannedAt        *time.Time
	BanReason       string `gorm:"not null;default:''"`
	// KipitidBanned and SessionsRevokedAt are kipitid's ban and last sign-out everywhere of the person.
	KipitidBanned     bool `gorm:"not null;default:false"`
	SessionsRevokedAt *time.Time
	// ImportOwedAt is when the link step linked the account, while kipitid has yet to take its friendships.
	ImportOwedAt *time.Time
	// Picture is the version of the person's picture at kipitid, "" without one.
	Picture string `gorm:"not null;default:''"`
	// AvatarID is the person's id at kipitid, "" for an account not of its world.
	AvatarID  string    `gorm:"not null;default:''"`
	CreatedAt time.Time `gorm:"not null"`
}

func (UserModel) TableName() string { return "users" }

// toDomain is the user as hikes show them: who they are, not their account.
func (m UserModel) toDomain() *domain.User {
	u := &domain.User{Visibility: social.Visibility(m.Visibility), Picture: m.Picture, AvatarID: m.AvatarID}
	u.ID, u.Email, u.Name, u.CreatedAt = m.ID.String(), deref(m.Email), m.Name, m.CreatedAt
	return u
}

// orNull stores "" as NULL, so accounts made here don't collide in the unique index.
// visibilities is every visibility, the strictest first, in SQL.
const visibilities = "'{private,friends,public}'::text[]"

// stricter is the stricter of visibilities a, which NULL leaves out, and b: SQL expressions.
func stricter(a, b string) string {
	return fmt.Sprintf("(CASE WHEN %[1]s IS NULL OR array_position(%[3]s, %[2]s) < array_position(%[3]s, %[1]s) THEN %[2]s ELSE %[1]s END)",
		a, b, visibilities)
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// KipitidCursorModel is how far the copy of a kipitid's people goes, one row per issuer.
type KipitidCursorModel struct {
	Issuer string `gorm:"primaryKey"`
	Epoch  string `gorm:"not null"`
	Seq    int64  `gorm:"not null"`
}

func (KipitidCursorModel) TableName() string { return "kipitid_cursors" }

// FriendshipModel is a friend request; AcceptedAt is set once accepted. A
// unique index on the unordered pair (see Migrate) allows one row per pair.
type FriendshipModel struct {
	RequesterID uuid.UUID `gorm:"type:uuid;primaryKey"`
	Requester   UserModel `gorm:"foreignKey:RequesterID;constraint:OnDelete:CASCADE"`
	AddresseeID uuid.UUID `gorm:"type:uuid;primaryKey;index"`
	Addressee   UserModel `gorm:"foreignKey:AddresseeID;constraint:OnDelete:CASCADE"`
	CreatedAt   time.Time `gorm:"not null"`
	AcceptedAt  *time.Time
}

func (FriendshipModel) TableName() string { return "friendships" }

func (m FriendshipModel) toSocial() social.Friendship {
	return social.Friendship{
		RequesterID: m.RequesterID.String(),
		AddresseeID: m.AddresseeID.String(),
		Accepted:    m.AcceptedAt != nil,
		CreatedAt:   m.CreatedAt,
	}
}

type HikeModel struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey"`
	UserID         uuid.UUID  `gorm:"type:uuid;not null;index"`
	User           UserModel  `gorm:"constraint:OnDelete:CASCADE"`
	Name           string     `gorm:"not null"`
	DistanceM      float64    `gorm:"type:double precision;not null"`
	ElevationGainM float64    `gorm:"type:double precision;not null"`
	StartedAt      *time.Time `gorm:"index"`
	DurationS      int64      `gorm:"not null"`
	Notes          string     `gorm:"not null;default:''"`
	Planned        bool       `gorm:"not null;default:false"`
	// Visibility caps how far the hike shows (domain.Hike.Visibility); NULL is none.
	Visibility     *string
	Labels         []HikeLabelModel      `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	BestEfforts    []HikeBestEffortModel `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	Tiles          []HikeTileModel       `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	ElevationLossM float64               `gorm:"type:double precision;not null;default:0"`
	MinEleM        *float64              `gorm:"type:double precision"`
	MaxEleM        *float64              `gorm:"type:double precision"`
	MovingS        *int64
	Pace           []domain.PaceBucket  `gorm:"type:jsonb;serializer:json"`
	DerivedVersion int                  `gorm:"not null;default:0;index"`
	Weather        []domain.WeatherHour `gorm:"type:jsonb;serializer:json"`
	// WeatherAt is when weather was fetched; null until then.
	WeatherAt *time.Time
	MinLon    float64          `gorm:"type:double precision;not null"`
	MinLat    float64          `gorm:"type:double precision;not null"`
	MaxLon    float64          `gorm:"type:double precision;not null"`
	MaxLat    float64          `gorm:"type:double precision;not null"`
	Geom      MultiLineStringZ `gorm:"type:geometry(MultiLineStringZ,4326);not null;index:idx_hikes_geom,type:gist"`
	GPXRaw    []byte           `gorm:"column:gpx_raw;type:bytea"`
	CreatedAt time.Time        `gorm:"not null"`
}

func (HikeModel) TableName() string { return "hikes" }

// HikeParticipantModel tags a user on someone else's hike.
type HikeParticipantModel struct {
	HikeID uuid.UUID `gorm:"type:uuid;primaryKey"`
	Hike   HikeModel `gorm:"constraint:OnDelete:CASCADE"`
	UserID uuid.UUID `gorm:"type:uuid;primaryKey;index"`
	User   UserModel `gorm:"constraint:OnDelete:CASCADE"`
	// Visibility caps the hike's showing through this person (domain.Hike.Visibility); NULL is none.
	Visibility *string
	CreatedAt  time.Time `gorm:"not null"`
}

func (HikeParticipantModel) TableName() string { return "hike_participants" }

// HikeLabelModel is one of the owner's labels on a hike.
type HikeLabelModel struct {
	HikeID uuid.UUID `gorm:"type:uuid;primaryKey"`
	Label  string    `gorm:"primaryKey"`
}

func (HikeLabelModel) TableName() string { return "hike_labels" }

// HikeBestEffortModel is a hike's fastest time over a standard distance.
type HikeBestEffortModel struct {
	HikeID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	DistanceM int       `gorm:"primaryKey"`
	DurationS int       `gorm:"not null"`
}

func (HikeBestEffortModel) TableName() string { return "hike_best_efforts" }

// HikeTileModel is a zoom-14 map tile a hike's track passes through.
type HikeTileModel struct {
	HikeID uuid.UUID `gorm:"type:uuid;primaryKey"`
	X      int       `gorm:"primaryKey;autoIncrement:false"`
	Y      int       `gorm:"primaryKey;autoIncrement:false"`
}

func (HikeTileModel) TableName() string { return "hike_tiles" }

func bestEffortsToDomain(ms []HikeBestEffortModel) []domain.BestEffort {
	out := make([]domain.BestEffort, len(ms))
	for i, m := range ms {
		out[i] = domain.BestEffort{DistanceM: m.DistanceM, DurationS: m.DurationS}
	}
	return out
}

func bestEffortModels(id uuid.UUID, efforts []domain.BestEffort) []HikeBestEffortModel {
	out := make([]HikeBestEffortModel, len(efforts))
	for i, e := range efforts {
		out[i] = HikeBestEffortModel{HikeID: id, DistanceM: e.DistanceM, DurationS: e.DurationS}
	}
	return out
}

func (m HikeModel) toDomain() domain.Hike {
	labels := make([]string, len(m.Labels))
	for i, l := range m.Labels {
		labels[i] = l.Label
	}
	var owner *domain.User
	if m.User.ID != uuid.Nil {
		owner = m.User.toDomain()
	}
	return domain.Hike{
		Owner:      owner,
		ID:         m.ID,
		UserID:     m.UserID,
		Name:       m.Name,
		DistanceM:  m.DistanceM,
		StartedAt:  m.StartedAt,
		DurationS:  m.DurationS,
		Notes:      m.Notes,
		Planned:    m.Planned,
		Visibility: social.Visibility(deref(m.Visibility)),
		Labels:     labels,
		HikeDerived: domain.HikeDerived{
			ElevationGainM: m.ElevationGainM,
			ElevationLossM: m.ElevationLossM,
			Pace:           m.Pace,
			MinEleM:        m.MinEleM,
			MaxEleM:        m.MaxEleM,
			MovingS:        m.MovingS,
			BestEfforts:    bestEffortsToDomain(m.BestEfforts),
		},
		DerivedVersion: m.DerivedVersion,
		Weather:        m.Weather,
		Bounds:         domain.Bounds{MinLon: m.MinLon, MinLat: m.MinLat, MaxLon: m.MaxLon, MaxLat: m.MaxLat},
		RawGPX:         m.GPXRaw,
		CreatedAt:      m.CreatedAt,
	}
}

// PeakModel is a named OpenStreetMap peak. Geom is only written and queried
// in SQL, so it is kept as its text form here.
type PeakModel struct {
	ID   int64    `gorm:"primaryKey;autoIncrement:false"`
	Name string   `gorm:"not null"`
	EleM *float64 `gorm:"type:double precision"`
	Geom string   `gorm:"type:geometry(Point,4326);not null;index:idx_peaks_geom,type:gist"`
}

func (PeakModel) TableName() string { return "peaks" }

// HikeKudosModel is one user's kudos on a hike.
type HikeKudosModel struct {
	HikeID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Hike      HikeModel `gorm:"constraint:OnDelete:CASCADE"`
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey;index"`
	User      UserModel `gorm:"constraint:OnDelete:CASCADE"`
	CreatedAt time.Time `gorm:"not null"`
}

func (HikeKudosModel) TableName() string { return "hike_kudos" }

// HikeCommentModel is a comment on a hike.
type HikeCommentModel struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	HikeID    uuid.UUID `gorm:"type:uuid;not null;index"`
	Hike      HikeModel `gorm:"constraint:OnDelete:CASCADE"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	User      UserModel `gorm:"constraint:OnDelete:CASCADE"`
	Body      string    `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
}

func (HikeCommentModel) TableName() string { return "hike_comments" }

func (m HikeCommentModel) toSocial() social.Comment {
	return social.Comment{ID: m.ID.String(), ItemID: m.HikeID.String(),
		Author: social.Person{ID: m.UserID.String(), Name: m.User.Name, Picture: m.User.Picture, AvatarID: m.User.AvatarID}, Body: m.Body, CreatedAt: m.CreatedAt}
}
