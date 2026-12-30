package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// NotificationReadModel is how far someone read: every notification until ReadAt for the key "", else the one with
// that ID.
type NotificationReadModel struct {
	UserID uuid.UUID `gorm:"type:uuid;primaryKey"`
	User   UserModel `gorm:"constraint:OnDelete:CASCADE"`
	Key    string    `gorm:"primaryKey"`
	ReadAt time.Time `gorm:"not null"`
}

func (NotificationReadModel) TableName() string { return "notification_reads" }

// migrateNotifications adds the table of what is read. What happened before it existed counts as read: nobody's bell
// starts with years of kudos.
func migrateNotifications(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		had := tx.Migrator().HasTable(&NotificationReadModel{})
		if err := tx.AutoMigrate(&NotificationReadModel{}); err != nil || had {
			return err
		}
		return tx.Exec("INSERT INTO notification_reads (user_id, key, read_at) SELECT id, '', now() FROM users").Error
	})
}

// NotificationRepository reads notifications from the tables of what happened.
type NotificationRepository struct {
	db *gorm.DB
	// friends is whether friendships notify: connected to kipitid, kipitid does.
	friends bool
}

func NewNotificationRepository(db *gorm.DB, friends bool) *NotificationRepository {
	return &NotificationRepository{db: db, friends: friends}
}

// notifications are @user's, as the table n: what others did, but the banned and those with a block between them, grouped by type and hike or person.
var notifications = `WITH events AS (
	SELECT 'kudos' AS type, k.hike_id, k.user_id AS actor_id, k.created_at AS at
		FROM hike_kudos k JOIN hikes h ON h.id = k.hike_id WHERE h.user_id = @user
	UNION ALL SELECT 'comment', c.hike_id, c.user_id, c.created_at
		FROM hike_comments c JOIN hikes h ON h.id = c.hike_id WHERE h.user_id = @user
	UNION ALL SELECT 'tagged', p.hike_id, h.user_id, p.created_at
		FROM hike_participants p JOIN hikes h ON h.id = p.hike_id WHERE p.user_id = @user
	UNION ALL SELECT 'friend_request', NULL, requester_id, created_at
		FROM friendships WHERE @friends AND addressee_id = @user AND accepted_at IS NULL
	UNION ALL SELECT 'friend_accepted', NULL, addressee_id, accepted_at
		FROM friendships WHERE @friends AND requester_id = @user AND accepted_at IS NOT NULL
), grouped AS (
	SELECT e.type || ':' || COALESCE(e.hike_id, e.actor_id) AS id, e.type, e.hike_id, MAX(e.at) AS at,
		COUNT(DISTINCT e.actor_id) AS actors, (ARRAY_AGG(e.actor_id ORDER BY e.at DESC, e.actor_id))[1] AS actor_id
	FROM events e JOIN users u ON u.id = e.actor_id
	WHERE e.actor_id <> @user AND u.banned_at IS NULL AND NOT u.kipitid_banned AND NOT ` + blocked("e.actor_id", "@user") + `
	GROUP BY 1, 2, 3
), n AS (
	SELECT g.*, EXISTS (SELECT 1 FROM notification_reads r
		WHERE r.user_id = @user AND r.key IN ('', g.id) AND r.read_at >= g.at) AS read
	FROM grouped g
)
`

// List returns a page of userID's notifications, the newest first, after the cursor when set.
func (r *NotificationRepository) List(ctx context.Context, userID uuid.UUID, after *domain.NotificationCursor, limit int) ([]domain.Notification, error) {
	args := map[string]any{"user": userID, "friends": r.friends, "limit": limit}
	where := ""
	if after != nil {
		where = "WHERE (n.at, n.id) < (@at, @id)"
		args["at"], args["id"] = after.At, after.ID
	}
	var out []domain.Notification
	err := r.db.WithContext(ctx).Raw(notifications+`SELECT n.*, u.name AS actor_name, u.picture AS actor_picture, u.avatar_id AS actor_avatar_id, h.name AS hike_name
FROM n JOIN users u ON u.id = n.actor_id LEFT JOIN hikes h ON h.id = n.hike_id
`+where+` ORDER BY n.at DESC, n.id DESC LIMIT @limit`, args).Scan(&out).Error
	return out, err
}

// CountUnread returns how many of userID's notifications are unread.
func (r *NotificationRepository) CountUnread(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	err := r.db.WithContext(ctx).Raw(notifications+"SELECT COUNT(*) FROM n WHERE NOT read",
		map[string]any{"user": userID, "friends": r.friends}).Scan(&n).Error
	return n, err
}

// MarkRead marks userID's notification id read, or all of them for "", as they were at until: what happened since
// stays unread. An id that is no notification of theirs (any more) changes nothing.
func (r *NotificationRepository) MarkRead(ctx context.Context, userID uuid.UUID, id string, until time.Time) error {
	return r.db.WithContext(ctx).Exec(notifications+`INSERT INTO notification_reads (user_id, key, read_at)
SELECT @user, @id, LEAST(@until, MAX(n.at)) FROM n WHERE @id = '' OR n.id = @id HAVING MAX(n.at) IS NOT NULL
ON CONFLICT (user_id, key) DO UPDATE SET read_at = GREATEST(notification_reads.read_at, EXCLUDED.read_at)`,
		map[string]any{"user": userID, "friends": r.friends, "id": id, "until": until}).Error
}
