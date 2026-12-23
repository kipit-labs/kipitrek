package hike

import (
	"context"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The lists of someone's hikes others read: what each viewer may see of them.

// List returns the hikes owner owns or is tagged on, if viewer may see owner's
// hikes, but those that do not show through owner to viewer (domain.Hike.Visibility).
func (s *Service) List(ctx context.Context, viewer, owner uuid.UUID) ([]domain.Hike, error) {
	shown, err := s.shown(ctx, viewer, owner)
	if err != nil {
		return nil, err
	}
	return s.hikes.ListByUser(ctx, viewer, owner, shown)
}

// shown is how far hikes must show through owner for viewer to see them, if viewer may see owner's hikes at all.
func (s *Service) shown(ctx context.Context, viewer, owner uuid.UUID) ([]social.Visibility, error) {
	if err := s.authorize(ctx, viewer, owner); err != nil {
		return nil, err
	}
	rel, err := s.access.Relation(ctx, socialID(viewer), socialID(owner))
	if err != nil {
		return nil, err
	}
	return social.VisibleTo(rel), nil
}

// FeedPageSize is how many hikes a page of the activity feed holds.
const FeedPageSize = 20

// Feed returns a page of friends' recent hikes and those userID was tagged on,
// after the cursor when set, with the cursor of the next page (nil at the end).
func (s *Service) Feed(ctx context.Context, userID uuid.UUID, after *domain.FeedCursor) ([]domain.Hike, *domain.FeedCursor, error) {
	hikes, err := s.hikes.ListFeed(ctx, userID, after, FeedPageSize)
	if err != nil || len(hikes) < FeedPageSize {
		return hikes, nil, err
	}
	last := hikes[len(hikes)-1]
	at := last.CreatedAt
	if last.StartedAt != nil {
		at = *last.StartedAt
	}
	return hikes, &domain.FeedCursor{At: at, ID: last.ID}, nil
}

// Tiles returns the explored tiles of each hike owner owns or is tagged on,
// if viewer may see owner's hikes.
func (s *Service) Tiles(ctx context.Context, viewer, owner uuid.UUID) (map[uuid.UUID][]domain.Tile, error) {
	if err := s.authorize(ctx, viewer, owner); err != nil {
		return nil, err
	}
	return s.hikes.ListTiles(ctx, owner)
}

// Tracks returns the tracks of the hikes List returns.
func (s *Service) Tracks(ctx context.Context, viewer, owner uuid.UUID) ([]domain.HikeTrack, error) {
	shown, err := s.shown(ctx, viewer, owner)
	if err != nil {
		return nil, err
	}
	return s.hikes.ListTracks(ctx, viewer, owner, shown, TrackTolerance)
}
