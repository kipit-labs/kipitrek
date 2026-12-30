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

// InteractionRepository is the social.InteractionRepo of kipitrek: the items
// are hikes, in hike_kudos and hike_comments.
type InteractionRepository struct {
	db *gorm.DB
}

func NewInteractionRepository(db *gorm.DB) *InteractionRepository {
	return &InteractionRepository{db: db}
}

// shownFrom is whether @viewer sees row i, a kudos or comment on hike h: not with a block between its author and them, or
// its author and the hike's owner, but one's own always.
func shownFrom(i string) string {
	return "(" + i + ".user_id = @viewer OR NOT " + blocked(i+".user_id", "@viewer") + " AND NOT " + blocked(i+".user_id", "h.user_id") + ")"
}

func (r *InteractionRepository) InteractionCounts(ctx context.Context, viewerID string, itemIDs []string) (map[string]social.Counts, error) {
	out := map[string]social.Counts{}
	var ids []uuid.UUID
	for _, s := range itemIDs {
		// A malformed id is no hike, which has no kudos or comments.
		if id, err := uuid.Parse(s); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	viewer, _ := uuid.Parse(viewerID) // uuid.Nil, who gave no kudos, when signed out
	var rows []struct {
		ID       uuid.UUID
		Kudos    int
		Comments int
		Kudoed   bool
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT * FROM (SELECT h.id,
  (SELECT COUNT(*) FROM hike_kudos k WHERE k.hike_id = h.id AND `+shownFrom("k")+`) AS kudos,
  (SELECT COUNT(*) FROM hike_comments c WHERE c.hike_id = h.id AND `+shownFrom("c")+`) AS comments,
  EXISTS (SELECT 1 FROM hike_kudos k WHERE k.hike_id = h.id AND k.user_id = @viewer) AS kudoed
FROM hikes h WHERE h.id IN @ids) t WHERE kudos > 0 OR comments > 0`, map[string]any{"viewer": viewer, "ids": ids}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID.String()] = social.Counts{Kudos: row.Kudos, Comments: row.Comments, Kudoed: row.Kudoed}
	}
	return out, nil
}

func (r *InteractionRepository) AddKudos(ctx context.Context, itemID, userID string, at time.Time) error {
	ids, err := parseIDs(itemID, userID)
	if err != nil {
		return err
	}
	m := HikeKudosModel{HikeID: ids[0], UserID: ids[1], CreatedAt: at}
	err = r.db.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return domain.ErrNotFound
	}
	return err
}

func (r *InteractionRepository) RemoveKudos(ctx context.Context, itemID, userID string) error {
	ids, err := parseIDs(itemID, userID)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Where("hike_id = ? AND user_id = ?", ids[0], ids[1]).Delete(&HikeKudosModel{}).Error
}

func (r *InteractionRepository) ListComments(ctx context.Context, viewerID, itemID string) ([]social.Comment, error) {
	ids, err := parseIDs(itemID)
	if err != nil {
		return nil, err
	}
	viewer, _ := uuid.Parse(viewerID) // uuid.Nil, who has no blocks, when signed out
	var ms []HikeCommentModel
	err = r.db.WithContext(ctx).
		Preload("User", func(db *gorm.DB) *gorm.DB { return db.Select("id, name, picture, avatar_id") }).
		Where("id IN (SELECT c.id FROM hike_comments c JOIN hikes h ON h.id = c.hike_id WHERE h.id = @hike AND "+shownFrom("c")+")",
			map[string]any{"hike": ids[0], "viewer": viewer}).
		Order("created_at, id").
		Find(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]social.Comment, len(ms))
	for i, m := range ms {
		out[i] = m.toSocial()
	}
	return out, nil
}

func (r *InteractionRepository) CreateComment(ctx context.Context, c social.Comment) (social.Comment, error) {
	ids, err := parseIDs(c.ItemID, c.Author.ID)
	if err != nil {
		return social.Comment{}, err
	}
	m := HikeCommentModel{ID: uuid.New(), HikeID: ids[0], UserID: ids[1], Body: c.Body, CreatedAt: c.CreatedAt}
	err = r.db.WithContext(ctx).Omit(clause.Associations).Create(&m).Error
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return social.Comment{}, domain.ErrNotFound
	}
	if err != nil {
		return social.Comment{}, err
	}
	if err := r.db.WithContext(ctx).Select("id, name, picture, avatar_id").First(&m.User, "id = ?", m.UserID).Error; err != nil {
		return social.Comment{}, mapErr(err)
	}
	return m.toSocial(), nil
}

func (r *InteractionRepository) GetComment(ctx context.Context, itemID, id string) (social.Comment, error) {
	ids, err := parseIDs(itemID, id)
	if err != nil {
		return social.Comment{}, err
	}
	var m HikeCommentModel
	if err := r.db.WithContext(ctx).Where("hike_id = ? AND id = ?", ids[0], ids[1]).First(&m).Error; err != nil {
		return social.Comment{}, mapErr(err)
	}
	return m.toSocial(), nil
}

func (r *InteractionRepository) DeleteComment(ctx context.Context, id string) error {
	ids, err := parseIDs(id)
	if err != nil {
		return err
	}
	return affected(r.db.WithContext(ctx).Where("id = ?", ids[0]).Delete(&HikeCommentModel{}))
}
