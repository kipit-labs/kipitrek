package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

type HikeRepository struct {
	db *gorm.DB
}

func NewHikeRepository(db *gorm.DB) *HikeRepository { return &HikeRepository{db: db} }

const hikeOrder = "started_at DESC NULLS LAST, created_at DESC"

// withOwner loads each hike's owner, minus their credentials.
func withOwner(db *gorm.DB) *gorm.DB {
	return db.Preload("User", func(db *gorm.DB) *gorm.DB {
		return db.Select("id, email, name, picture, avatar_id, visibility, created_at")
	})
}

// withDetails loads each hike's labels in alphabetical order and its best efforts.
func withDetails(db *gorm.DB) *gorm.DB {
	return db.
		Preload("Labels", func(db *gorm.DB) *gorm.DB { return db.Order("label") }).
		Preload("BestEfforts", func(db *gorm.DB) *gorm.DB { return db.Order("distance_m") })
}

// ownedOrTagged matches the hikes of a user, including those they are tagged on.
const ownedOrTagged = "user_id = ? OR id IN (SELECT hike_id FROM hike_participants WHERE user_id = ?)"

// shownThrough matches the hikes a user owns or is tagged on that show through them to a viewer who sees shown of
// theirs: with no cap on the hike or on it through the user (domain.Hike.Visibility), or ones of shown, and no block
// between its owner and the viewer, unless both are on it.
func shownThrough(viewer, userID uuid.UUID, shown []social.Visibility) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where(`(hikes.visibility IS NULL OR hikes.visibility IN @shown) AND (hikes.user_id = @user
			OR hikes.id IN (SELECT p.hike_id FROM hike_participants p WHERE p.user_id = @user AND (p.visibility IS NULL OR p.visibility IN @shown)))
			AND (NOT `+blocked("hikes.user_id", "@viewer")+` OR `+viewerOn("hikes")+`)`,
			map[string]any{"viewer": viewer, "user": userID, "shown": shown})
	}
}

// seenBy is whether @viewer sees users on hike h, one of its participants: not with a block between them, unless
// @viewer is on it too.
var seenBy = "(NOT " + blocked("users.id", "@viewer") + " OR " + viewerOn("h") + ")"

func (r *HikeRepository) Create(ctx context.Context, h *domain.Hike) error {
	g, err := segmentsToGeom(h.Segments)
	if err != nil {
		return err
	}
	m := HikeModel{
		ID:             h.ID,
		UserID:         h.UserID,
		Name:           h.Name,
		Notes:          h.Notes,
		Planned:        h.Planned,
		DistanceM:      h.DistanceM,
		ElevationGainM: h.ElevationGainM,
		StartedAt:      h.StartedAt,
		DurationS:      h.DurationS,
		ElevationLossM: h.ElevationLossM,
		MinEleM:        h.MinEleM,
		MaxEleM:        h.MaxEleM,
		MovingS:        h.MovingS,
		Pace:           h.Pace,
		DerivedVersion: h.DerivedVersion,
		MinLon:         h.Bounds.MinLon,
		MinLat:         h.Bounds.MinLat,
		MaxLon:         h.Bounds.MaxLon,
		MaxLat:         h.Bounds.MaxLat,
		Geom:           g,
		GPXRaw:         h.RawGPX,
		CreatedAt:      h.CreatedAt,
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Create(&m).Error; err != nil {
			return err
		}
		if err := createBestEfforts(tx, h.ID, h.BestEfforts); err != nil {
			return err
		}
		return createTiles(tx, h.ID, h.Tiles)
	})
}

func createTiles(tx *gorm.DB, id uuid.UUID, tiles []domain.Tile) error {
	if len(tiles) == 0 {
		return nil
	}
	ms := make([]HikeTileModel, len(tiles))
	for i, t := range tiles {
		ms[i] = HikeTileModel{HikeID: id, X: t.X, Y: t.Y}
	}
	return tx.CreateInBatches(&ms, 1000).Error
}

func createBestEfforts(tx *gorm.DB, id uuid.UUID, efforts []domain.BestEffort) error {
	if len(efforts) == 0 {
		return nil
	}
	ms := bestEffortModels(id, efforts)
	return tx.Create(&ms).Error
}

func (r *HikeRepository) ListByUser(ctx context.Context, viewer, userID uuid.UUID, shown []social.Visibility) ([]domain.Hike, error) {
	var ms []HikeModel
	err := r.db.WithContext(ctx).
		Scopes(withOwner, withDetails, shownThrough(viewer, userID, shown)).
		Omit("geom", "gpx_raw").
		Order(hikeOrder).
		Find(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]domain.Hike, len(ms))
	for i, m := range ms {
		out[i] = m.toDomain()
	}
	if err := r.loadParticipants(ctx, viewer, out); err != nil {
		return nil, err
	}
	return out, nil
}

// loadParticipants fills each hike's participants, those viewer sees (seenBy), with one query.
func (r *HikeRepository) loadParticipants(ctx context.Context, viewer uuid.UUID, hikes []domain.Hike) error {
	if len(hikes) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(hikes))
	byID := make(map[uuid.UUID]*domain.Hike, len(hikes))
	for i := range hikes {
		ids[i] = hikes[i].ID
		byID[hikes[i].ID] = &hikes[i]
	}
	var rows []struct {
		HikeID uuid.UUID
		UserModel
	}
	err := r.db.WithContext(ctx).
		Table("users").
		// Each as far as the hike shows through them.
		Select("p.hike_id, users.id, users.email, users.name, users.picture, users.avatar_id, "+stricter("p.visibility", "users.visibility")+" AS visibility, users.created_at").
		Joins("JOIN hike_participants p ON p.user_id = users.id").
		Joins("JOIN hikes h ON h.id = p.hike_id").
		Where("h.id IN ?", ids).
		Where(seenBy, map[string]any{"viewer": viewer}).
		Order("p.created_at").
		Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		h := byID[row.HikeID]
		h.Participants = append(h.Participants, *row.toDomain())
	}
	return nil
}

func (r *HikeRepository) GetByID(ctx context.Context, userID, id uuid.UUID) (*domain.Hike, error) {
	var m HikeModel
	err := r.db.WithContext(ctx).
		Scopes(withDetails).
		Omit("geom", "gpx_raw").
		Where("user_id = ? AND id = ?", userID, id).
		First(&m).Error
	if err != nil {
		return nil, mapErr(err)
	}
	h := m.toDomain()
	return &h, nil
}

func (r *HikeRepository) Find(ctx context.Context, id uuid.UUID) (*domain.Hike, error) {
	var m HikeModel
	if err := r.db.WithContext(ctx).Scopes(withOwner, withDetails).Omit("geom", "gpx_raw").Where("id = ?", id).First(&m).Error; err != nil {
		return nil, mapErr(err)
	}
	h := m.toDomain()
	return &h, nil
}

func (r *HikeRepository) GetRawGPX(ctx context.Context, userID, id uuid.UUID) ([]byte, error) {
	var m HikeModel
	err := r.db.WithContext(ctx).
		Select("gpx_raw").
		Where("user_id = ? AND id = ?", userID, id).
		First(&m).Error
	if err != nil {
		return nil, mapErr(err)
	}
	return m.GPXRaw, nil
}

func (r *HikeRepository) Update(ctx context.Context, userID, id uuid.UUID, u domain.HikeUpdate) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&HikeModel{}).Where("user_id = ? AND id = ?", userID, id).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		cols := map[string]any{}
		if u.Name != nil {
			cols["name"] = *u.Name
		}
		if u.Notes != nil {
			cols["notes"] = *u.Notes
		}
		if u.Planned != nil {
			cols["planned"] = *u.Planned
		}
		if u.Visibility != nil {
			cols["visibility"] = orNull(string(*u.Visibility))
		}
		if len(cols) > 0 {
			if err := tx.Model(&HikeModel{}).Where("id = ?", id).Updates(cols).Error; err != nil {
				return err
			}
		}
		if u.Labels == nil {
			return nil
		}
		if err := tx.Where("hike_id = ?", id).Delete(&HikeLabelModel{}).Error; err != nil {
			return err
		}
		if len(*u.Labels) == 0 {
			return nil
		}
		ms := make([]HikeLabelModel, len(*u.Labels))
		for i, l := range *u.Labels {
			ms[i] = HikeLabelModel{HikeID: id, Label: l}
		}
		return tx.Omit(clause.Associations).Create(&ms).Error
	})
}

func (r *HikeRepository) ListLabels(ctx context.Context, userID uuid.UUID) ([]string, error) {
	var labels []string
	err := r.db.WithContext(ctx).
		Model(&HikeLabelModel{}).
		Joins("JOIN hikes h ON h.id = hike_labels.hike_id").
		Where("h.user_id = ?", userID).
		Group("label").
		Order("COUNT(*) DESC, label").
		Pluck("label", &labels).Error
	return labels, err
}

func (r *HikeRepository) Delete(ctx context.Context, userID, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Delete(&HikeModel{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *HikeRepository) DeleteMany(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, ids).Delete(&HikeModel{})
	return res.RowsAffected, res.Error
}

func (r *HikeRepository) ListParticipants(ctx context.Context, viewer, hikeID uuid.UUID) ([]domain.User, error) {
	var ms []UserModel
	err := r.db.WithContext(ctx).
		Select("users.id, users.email, users.name, users.picture, users.avatar_id, "+stricter("p.visibility", "users.visibility")+" AS visibility, users.created_at").
		Joins("JOIN hike_participants p ON p.user_id = users.id").
		Joins("JOIN hikes h ON h.id = p.hike_id").
		Where("h.id = ?", hikeID).
		Where(seenBy, map[string]any{"viewer": viewer}).
		Order("p.created_at").
		Find(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]domain.User, len(ms))
	for i, m := range ms {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *HikeRepository) AddParticipant(ctx context.Context, hikeID, userID uuid.UUID, at time.Time) error {
	m := HikeParticipantModel{HikeID: hikeID, UserID: userID, CreatedAt: at}
	err := r.db.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return domain.ErrNotFound
	}
	return err
}

func (r *HikeRepository) RemoveParticipant(ctx context.Context, hikeID, userID uuid.UUID) error {
	return r.db.WithContext(ctx).Where("hike_id = ? AND user_id = ?", hikeID, userID).Delete(&HikeParticipantModel{}).Error
}

// mine selects the hikes h2 the user owns or is tagged on.
const mine = `(h2.user_id = @user OR h2.id IN (SELECT hike_id FROM hike_participants WHERE user_id = @user))`

// sameTrack is whether the tracks of h1 and h2 stay within @max meters of each other. Overlapping bounds narrow the
// candidates before the Hausdorff distance, which is measured on ~10 m simplified tracks in web mercator and scaled
// back to ground meters.
const sameTrack = `h2.min_lon <= h1.max_lon AND h2.max_lon >= h1.min_lon
  AND h2.min_lat <= h1.max_lat AND h2.max_lat >= h1.min_lat
  AND ST_HausdorffDistance(
        ST_Transform(ST_Force2D(ST_Simplify(h1.geom, 0.0001)), 3857),
        ST_Transform(ST_Force2D(ST_Simplify(h2.geom, 0.0001)), 3857)
      ) * cos(radians((h1.min_lat + h1.max_lat) / 2)) <= @max`

// similarHikes finds the viewer's hikes that follow the same route as a given
// hike: about as long (within 20%), so the costly comparison runs on few.
const similarHikes = `
SELECT h2.id FROM hikes h1
JOIN hikes h2 ON h2.id <> h1.id
WHERE h1.id = @hike AND ` + mine + `
  AND NOT h2.planned
  AND h2.distance_m BETWEEN h1.distance_m / 1.25 AND h1.distance_m * 1.25
  AND ` + sameTrack

// duplicateHikes finds the user's hikes that a new one, given by its columns, repeats.
const duplicateHikes = `
WITH h1 AS (SELECT CAST(@geom AS geometry) AS geom, CAST(@started AS timestamptz) AS started_at,
  CAST(@distance AS double precision) AS distance_m, CAST(@min_lon AS double precision) AS min_lon,
  CAST(@min_lat AS double precision) AS min_lat, CAST(@max_lon AS double precision) AS max_lon,
  CAST(@max_lat AS double precision) AS max_lat)
SELECT h2.id FROM h1, hikes h2
WHERE ` + mine + `
  AND h2.planned = @planned
  AND (h2.planned OR CASE WHEN h1.started_at IS NULL OR h2.started_at IS NULL
    THEN h2.distance_m BETWEEN h1.distance_m * 0.98 AND h1.distance_m * 1.02
    ELSE abs(extract(epoch FROM h2.started_at - h1.started_at)) <= @within END)
  AND ` + sameTrack + `
ORDER BY h2.created_at LIMIT 1`

// feedHikes selects the done hikes of friends who share their hikes, but those
// capped private (domain.Hike.Visibility), and those the user was tagged on,
// excluding the user's own.
var feedHikes = `NOT planned AND user_id <> @user AND (
  user_id IN (
    SELECT u.id FROM friendships f
    JOIN users u ON u.id = CASE WHEN f.requester_id = @user THEN f.addressee_id ELSE f.requester_id END
    WHERE f.accepted_at IS NOT NULL AND @user IN (f.requester_id, f.addressee_id)
      AND u.visibility IN ('friends', 'public') AND NOT ` + blocked("u.id", "@user") + `)
    AND COALESCE(hikes.visibility, 'public') <> 'private'
  OR id IN (SELECT hike_id FROM hike_participants WHERE user_id = @user))`

const feedSortKey = "COALESCE(started_at, created_at)"

func (r *HikeRepository) ListFeed(ctx context.Context, userID uuid.UUID, after *domain.FeedCursor, limit int) ([]domain.Hike, error) {
	q := r.db.WithContext(ctx).
		Scopes(withOwner, withDetails).
		Omit("geom", "gpx_raw").
		Where(feedHikes, map[string]any{"user": userID})
	if after != nil {
		q = q.Where("("+feedSortKey+", id) < (?, ?)", after.At, after.ID)
	}
	var ms []HikeModel
	if err := q.Order(feedSortKey + " DESC, id DESC").Limit(limit).Find(&ms).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Hike, len(ms))
	for i, m := range ms {
		out[i] = m.toDomain()
	}
	if err := r.loadParticipants(ctx, userID, out); err != nil {
		return nil, err
	}
	return out, nil
}
