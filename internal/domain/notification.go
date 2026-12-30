package domain

import (
	"time"

	"github.com/google/uuid"
)

// NotificationType is what happened.
type NotificationType string

const (
	NotifyKudos          NotificationType = "kudos"           // on a hike of yours
	NotifyComment        NotificationType = "comment"         // on a hike of yours
	NotifyTagged         NotificationType = "tagged"          // on someone's hike
	NotifyFriendRequest  NotificationType = "friend_request"  // still to answer
	NotifyFriendAccepted NotificationType = "friend_accepted" // of a request you sent
)

// Notification tells someone what others did, grouped: the kudos on one hike are one notification. It is read from
// what happened (kudos, comments, tags, friendships), so it goes when that is undone.
type Notification struct {
	// ID names the group: its type, and the hike or person it is about.
	ID   string
	Type NotificationType
	// ActorID and ActorName are who did it last, one of Actors people.
	ActorID   uuid.UUID
	ActorName string
	// ActorPicture and ActorAvatarID are User.Picture and User.AvatarID of theirs.
	ActorPicture  string
	ActorAvatarID string
	Actors        int
	// HikeID and HikeName are nil about a friendship.
	HikeID   *uuid.UUID
	HikeName *string
	// At is when it last happened.
	At   time.Time
	Read bool
}

// NotificationCursor marks where a page of notifications ended: its last one's time and ID.
type NotificationCursor struct {
	At time.Time
	ID string
}
