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
	Visibility   string  `gorm:"not null;default:private"`
	Language     string  `gorm:"not null;default:''"`
	// EmailVerifiedAt is nil until the email verification link is followed.
	EmailVerifiedAt *time.Time
	IsAdmin         bool `gorm:"not null;default:false"`
	BannedAt        *time.Time
	BanReason       string `gorm:"not null;default:''"`
	InvitedAt       *time.Time
	// Issuer and Subject are who the user is at the OpenID Connect provider, unique together; NULL for an account
	// made here (any number of them).
	Issuer  *string `gorm:"uniqueIndex:idx_users_issuer_subject"`
	Subject *string `gorm:"uniqueIndex:idx_users_issuer_subject"`
	// KipitidBanned and SessionsRevokedAt are kipitid's ban and last sign-out everywhere of the person.
	KipitidBanned     bool `gorm:"not null;default:false"`
	SessionsRevokedAt *time.Time
	// ImportOwedAt is when the link step linked the account, while kipitid has yet to take its friendships;
	// ProfileOwedAt is set while its profile is still its own from before kipitid's: the first one kipitid's sync
	// brings keeps the hikes that followed it from showing to more people (People.UpsertUser).
	ImportOwedAt, ProfileOwedAt *time.Time
	CreatedAt                   time.Time `gorm:"not null"`
}

func (UserModel) TableName() string { return "users" }

func (m UserModel) toDomain() *domain.User {
	return &domain.User{
		ID:                m.ID,
		Email:             deref(m.Email),
		Name:              m.Name,
		PasswordHash:      m.PasswordHash,
		Visibility:        social.Visibility(m.Visibility),
		Language:          domain.Language(m.Language),
		EmailVerifiedAt:   m.EmailVerifiedAt,
		IsAdmin:           m.IsAdmin,
		BannedAt:          m.BannedAt,
		BanReason:         m.BanReason,
		InvitedAt:         m.InvitedAt,
		Issuer:            deref(m.Issuer),
		Subject:           deref(m.Subject),
		KipitidBanned:     m.KipitidBanned,
		SessionsRevokedAt: m.SessionsRevokedAt,
		ImportOwed:        m.ImportOwedAt != nil,
		CreatedAt:         m.CreatedAt,
	}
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

type SessionModel struct {
	TokenHash string    `gorm:"primaryKey"`
	ID        uuid.UUID `gorm:"type:uuid;not null;default:gen_random_uuid();uniqueIndex"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	User      UserModel `gorm:"constraint:OnDelete:CASCADE"`
	UserAgent string    `gorm:"not null;default:''"`
	IP        string    `gorm:"not null;default:''"`
	ExpiresAt time.Time `gorm:"not null;index"`
	// LastUsedAt is nil on sessions from before it was tracked.
	LastUsedAt *time.Time
	CreatedAt  time.Time `gorm:"not null"`
	// IDToken, AuthAt, Admin and SID are what the provider said at a sign-in there; empty for any other. Sessions
	// from before SID was kept have none.
	IDToken string `gorm:"not null;default:''"`
	AuthAt  *time.Time
	Admin   bool   `gorm:"not null;default:false"`
	SID     string `gorm:"column:sid;not null;default:''"`
}

func (SessionModel) TableName() string { return "sessions" }

func (m SessionModel) toDomain() *domain.Session {
	lastUsed := m.CreatedAt
	if m.LastUsedAt != nil {
		lastUsed = *m.LastUsedAt
	}
	return &domain.Session{
		ID:         m.ID,
		TokenHash:  m.TokenHash,
		UserID:     m.UserID,
		UserAgent:  m.UserAgent,
		IP:         m.IP,
		ExpiresAt:  m.ExpiresAt,
		LastUsedAt: lastUsed,
		CreatedAt:  m.CreatedAt,
		IDToken:    m.IDToken,
		AuthAt:     m.AuthAt,
		Admin:      m.Admin,
		SID:        m.SID,
	}
}

// EmailVerificationModel is a pending verification link, one per user.
type EmailVerificationModel struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	User      UserModel `gorm:"constraint:OnDelete:CASCADE"`
	TokenHash string    `gorm:"not null;uniqueIndex"`
	ExpiresAt time.Time `gorm:"not null;index"`
	CreatedAt time.Time `gorm:"not null"`
}

func (EmailVerificationModel) TableName() string { return "email_verifications" }

func (m EmailVerificationModel) toDomain() *domain.EmailVerification {
	return &domain.EmailVerification{TokenHash: m.TokenHash, UserID: m.UserID, ExpiresAt: m.ExpiresAt, CreatedAt: m.CreatedAt}
}

// PasswordResetModel is a pending password reset link, one per user.
type PasswordResetModel struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	User      UserModel `gorm:"constraint:OnDelete:CASCADE"`
	TokenHash string    `gorm:"not null;uniqueIndex"`
	ExpiresAt time.Time `gorm:"not null;index"`
	CreatedAt time.Time `gorm:"not null"`
}

func (PasswordResetModel) TableName() string { return "password_resets" }

func (m PasswordResetModel) toDomain() *domain.PasswordReset {
	return &domain.PasswordReset{TokenHash: m.TokenHash, UserID: m.UserID, ExpiresAt: m.ExpiresAt, CreatedAt: m.CreatedAt}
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
	// Visibility caps the hike's showing through its owner (domain.Hike.Visibility); NULL is none.
	Visibility     *string
	Labels         []HikeLabelModel      `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	BestEfforts    []HikeBestEffortModel `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	Tiles          []HikeTileModel       `gorm:"foreignKey:HikeID;constraint:OnDelete:CASCADE"`
	ElevationLossM float64               `gorm:"type:double precision;not null;default:0"`
	MinEleM        *float64              `gorm:"type:double precision"`
	MaxEleM        *float64              `gorm:"type:double precision"`
	MovingS        *int64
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
		Owner:          owner,
		ID:             m.ID,
		UserID:         m.UserID,
		Name:           m.Name,
		DistanceM:      m.DistanceM,
		ElevationGainM: m.ElevationGainM,
		StartedAt:      m.StartedAt,
		DurationS:      m.DurationS,
		Notes:          m.Notes,
		Planned:        m.Planned,
		Visibility:     social.Visibility(deref(m.Visibility)),
		Labels:         labels,
		HikeDerived: domain.HikeDerived{
			ElevationLossM: m.ElevationLossM,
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
		Author: social.Person{ID: m.UserID.String(), Name: m.User.Name}, Body: m.Body, CreatedAt: m.CreatedAt}
}
