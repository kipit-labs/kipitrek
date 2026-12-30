package dto

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Notification is what others did about one hike or friendship: Actor did it last, one of Actors people.
type Notification struct {
	ID     string                  `json:"id"`
	Type   domain.NotificationType `json:"type"`
	Actor  NotificationActor       `json:"actor"`
	Actors int                     `json:"actors"`
	Hike   *HikeRef                `json:"hike,omitempty"`
	At     time.Time               `json:"at"`
	Read   bool                    `json:"read"`
}

type NotificationActor struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Picture and AvatarID are PublicUser's.
	Picture  string `json:"picture,omitempty"`
	AvatarID string `json:"avatarId,omitempty"`
}

// Notifications is a page of them; Next is the cursor of the next page, null on the last.
type Notifications struct {
	Notifications []Notification `json:"notifications"`
	Next          *string        `json:"next"`
}

func NewNotifications(ns []domain.Notification, more bool) Notifications {
	out := Notifications{Notifications: make([]Notification, len(ns))}
	for i, n := range ns {
		out.Notifications[i] = Notification{ID: n.ID, Type: n.Type, Actor: NotificationActor{ID: n.ActorID, Name: n.ActorName, Picture: n.ActorPicture, AvatarID: n.ActorAvatarID},
			Actors: n.Actors, At: n.At.UTC(), Read: n.Read}
		if n.HikeID != nil && n.HikeName != nil {
			out.Notifications[i].Hike = &HikeRef{ID: n.HikeID.String(), Name: *n.HikeName}
		}
	}
	if more && len(ns) > 0 {
		last := ns[len(ns)-1]
		c := last.At.UTC().Format(time.RFC3339Nano) + "_" + last.ID
		out.Next = &c
	}
	return out
}

// ParseNotificationCursor reads a cursor made by NewNotifications.
func ParseNotificationCursor(s string) (*domain.NotificationCursor, error) {
	at, id, ok := strings.Cut(s, "_")
	if !ok {
		return nil, fmt.Errorf("malformed cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, err
	}
	return &domain.NotificationCursor{At: t, ID: id}, nil
}

// UnreadCount is how many notifications are unread.
type UnreadCount struct {
	Count int `json:"count"`
}

// ReadNotifications marks one notification read, or all without an ID, as they were at Until: the newest one's time.
type ReadNotifications struct {
	ID    string    `json:"id"`
	Until time.Time `json:"until"`
}
