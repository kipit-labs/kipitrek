package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The blocks of FriendshipRepository (social.BlockRepo), and what they hide.

// blocked is whether users a and b, SQL expressions, have a block between them, either way round.
func blocked(a, b string) string {
	return "EXISTS (SELECT 1 FROM blocks WHERE (blocker_id = " + a + " AND blocked_id = " + b +
		") OR (blocker_id = " + b + " AND blocked_id = " + a + "))"
}

// viewerOn is whether @viewer is on hike h: theirs, or tagged on it. Two people on one hike both keep it, whoever
// blocked whom.
func viewerOn(h string) string {
	return "(" + h + ".user_id = @viewer OR EXISTS (SELECT 1 FROM hike_participants v WHERE v.hike_id = " + h + ".id AND v.user_id = @viewer))"
}

func (r *FriendshipRepository) CreateBlock(ctx context.Context, b social.Block) error {
	ids, err := parseIDs(b.BlockerID, b.BlockedID)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Exec("INSERT INTO blocks (blocker_id, blocked_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			ids[0], ids[1], b.CreatedAt).Error
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return tx.Where(pairClause, ids[0], ids[1], ids[1], ids[0]).Delete(&FriendshipModel{}).Error
	})
}

func (r *FriendshipRepository) DeleteBlock(ctx context.Context, blockerID, blockedID string) error {
	ids, err := parseIDs(blockerID, blockedID)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := affected(tx.Exec("DELETE FROM blocks WHERE blocker_id = ? AND blocked_id = ?", ids[0], ids[1])); err != nil {
			return err
		}
		return tx.Where("requester_id = ? AND addressee_id = ? AND accepted_at IS NULL", ids[1], ids[0]).Delete(&FriendshipModel{}).Error
	})
}

func (r *FriendshipRepository) BlocksBetween(ctx context.Context, a, b string) (aBlocked, bBlocked bool, err error) {
	ids, err := parseIDs(a, b)
	if err != nil {
		return false, false, nil //nolint:nilerr // a malformed id is nobody
	}
	var blockers []uuid.UUID
	err = r.db.WithContext(ctx).Raw("SELECT blocker_id FROM blocks WHERE (blocker_id = ? AND blocked_id = ?) OR (blocker_id = ? AND blocked_id = ?)",
		ids[0], ids[1], ids[1], ids[0]).Scan(&blockers).Error
	for _, id := range blockers {
		aBlocked, bBlocked = aBlocked || id == ids[0], bBlocked || id == ids[1]
	}
	return aBlocked, bBlocked, err
}

func (r *FriendshipRepository) ListBlocks(ctx context.Context, blockerID string) ([]social.Person, error) {
	ids, err := parseIDs(blockerID)
	if err != nil {
		return nil, err
	}
	var ms []UserModel
	err = r.db.WithContext(ctx).Raw(`SELECT u.id, u.name, u.email, u.picture, u.avatar_id FROM blocks b JOIN users u ON u.id = b.blocked_id
		WHERE b.blocker_id = ? ORDER BY b.created_at DESC, u.id`, ids[0]).Scan(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]social.Person, len(ms))
	for i, m := range ms {
		out[i] = socialPerson(m)
	}
	return out, nil
}

const (
	// moveBlocks moves the blocks of user @from, made and received, onto @to.
	moveBlocks = `INSERT INTO blocks (blocker_id, blocked_id, created_at)
		SELECT @to, blocked_id, created_at FROM blocks WHERE blocker_id = @from AND blocked_id <> @to
		UNION ALL SELECT blocker_id, @to, created_at FROM blocks WHERE blocked_id = @from AND blocker_id <> @to
		ON CONFLICT DO NOTHING`
	// endBlocked ends the friendships of @to a block ends; a request the person blocked sent stays, as they alone see it.
	endBlocked = `DELETE FROM friendships f USING blocks b WHERE @to IN (f.requester_id, f.addressee_id)
		AND ((b.blocker_id = f.requester_id AND b.blocked_id = f.addressee_id)
			OR (b.blocker_id = f.addressee_id AND b.blocked_id = f.requester_id AND f.accepted_at IS NOT NULL))`
)
