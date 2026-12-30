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

// FriendshipRepository is the social.Repo of kipitrek: people are its users.
type FriendshipRepository struct {
	db *gorm.DB
}

func NewFriendshipRepository(db *gorm.DB) *FriendshipRepository { return &FriendshipRepository{db: db} }

const pairClause = "(requester_id = ? AND addressee_id = ?) OR (requester_id = ? AND addressee_id = ?)"

// parseIDs reads the ids the social rules pass; a malformed one matches no
// row, so it is not found.
func parseIDs(ids ...string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, len(ids))
	for i, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, domain.ErrNotFound
		}
		out[i] = id
	}
	return out, nil
}

// socialPerson is what others see of a user, who joined kipitrek when they have an email here (domain.User.Joined).
func socialPerson(m UserModel) social.Person {
	joined := m.Email != nil
	return social.Person{ID: m.ID.String(), Name: m.Name, Joined: &joined, Picture: m.Picture, AvatarID: m.AvatarID}
}

func (r *FriendshipRepository) GetPerson(ctx context.Context, id string) (social.Person, social.Visibility, error) {
	ids, err := parseIDs(id)
	if err != nil {
		return social.Person{}, "", err
	}
	var m UserModel
	if err := r.db.WithContext(ctx).Select("id, name, visibility, email, picture, avatar_id").First(&m, "id = ?", ids[0]).Error; err != nil {
		return social.Person{}, "", mapErr(err)
	}
	return socialPerson(m), social.Visibility(m.Visibility), nil
}

func (r *FriendshipRepository) GetFriendship(ctx context.Context, a, b string) (social.Friendship, error) {
	ids, err := parseIDs(a, b)
	if err != nil {
		return social.Friendship{}, err
	}
	var m FriendshipModel
	if err := r.db.WithContext(ctx).Where(pairClause, ids[0], ids[1], ids[1], ids[0]).First(&m).Error; err != nil {
		return social.Friendship{}, mapErr(err)
	}
	return m.toSocial(), nil
}

func (r *FriendshipRepository) CreateFriendship(ctx context.Context, f social.Friendship) error {
	ids, err := parseIDs(f.RequesterID, f.AddresseeID)
	if err != nil {
		return err
	}
	m := FriendshipModel{RequesterID: ids[0], AddresseeID: ids[1], CreatedAt: f.CreatedAt}
	err = r.db.WithContext(ctx).Omit(clause.Associations).Create(&m).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return domain.ErrConflict
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return domain.ErrNotFound
	}
	return err
}

func (r *FriendshipRepository) AcceptFriendship(ctx context.Context, requesterID, addresseeID string, at time.Time) error {
	ids, err := parseIDs(requesterID, addresseeID)
	if err != nil {
		return err
	}
	res := r.db.WithContext(ctx).
		Model(&FriendshipModel{}).
		Where("requester_id = ? AND addressee_id = ? AND accepted_at IS NULL", ids[0], ids[1]).
		Update("accepted_at", at)
	return affected(res)
}

func (r *FriendshipRepository) DeleteFriendship(ctx context.Context, a, b string) error {
	ids, err := parseIDs(a, b)
	if err != nil {
		return err
	}
	return affected(r.db.WithContext(ctx).Where(pairClause, ids[0], ids[1], ids[1], ids[0]).Delete(&FriendshipModel{}))
}

// affected is ErrNotFound when the statement matched no row.
func affected(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *FriendshipRepository) ListConnections(ctx context.Context, userID string) ([]social.Connection, error) {
	ids, err := parseIDs(userID)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		UserModel
		RequesterID uuid.UUID
		AcceptedAt  *time.Time
		Since       time.Time
	}
	err = r.db.WithContext(ctx).
		Table("friendships f").
		Select("u.id, u.name, u.email, u.picture, u.avatar_id, f.requester_id, f.accepted_at, COALESCE(f.accepted_at, f.created_at) AS since").
		Joins("JOIN users u ON u.id = CASE WHEN f.requester_id = ? THEN f.addressee_id ELSE f.requester_id END", ids[0]).
		Where("f.requester_id = ? OR f.addressee_id = ?", ids[0], ids[0]).
		// Not the requests of people they blocked, which only those see.
		Where("NOT (f.addressee_id = ? AND f.accepted_at IS NULL AND EXISTS (SELECT 1 FROM blocks WHERE blocker_id = ? AND blocked_id = f.requester_id))", ids[0], ids[0]).
		Order("since DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]social.Connection, len(rows))
	for i, row := range rows {
		f := social.Friendship{RequesterID: row.RequesterID.String(), Accepted: row.AcceptedAt != nil}
		out[i] = social.Connection{Person: socialPerson(row.UserModel), Relation: f.RelationFor(userID), Since: row.Since}
	}
	return out, nil
}
