package hike

import (
	"context"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The lists of someone's hikes others read: what each viewer may see of them.

// List returns the hikes owner owns or is tagged on, if viewer may see owner's hikes.
func (s *Service) List(ctx context.Context, viewer, owner uuid.UUID) ([]domain.Hike, error) {
	if err := s.authorize(ctx, viewer, owner); err != nil {
		return nil, err
	}
	hikes, err := s.hikes.ListByUser(ctx, owner)
	if err != nil {
		return nil, err
	}
	out := hikes[:0]
	for i := range hikes {
		ok, err := s.visible(ctx, viewer, &hikes[i])
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, hikes[i])
		}
	}
	return out, nil
}

// visible reports whether viewer, who may see the hikes of the person whose hikes h is listed with, may see h: one
// with a visibility of its own may show to fewer people.
func (s *Service) visible(ctx context.Context, viewer uuid.UUID, h *domain.Hike) (bool, error) {
	if h.Visibility == "" {
		return true, nil
	}
	return s.access.CanViewItem(ctx, socialID(viewer), socialItem(h))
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

func (s *Service) Tracks(ctx context.Context, viewer, owner uuid.UUID) ([]domain.HikeTrack, error) {
	if err := s.authorize(ctx, viewer, owner); err != nil {
		return nil, err
	}
	tracks, err := s.hikes.ListTracks(ctx, owner, TrackTolerance)
	if err != nil {
		return nil, err
	}
	out := tracks[:0]
	for _, t := range tracks {
		if t.Visibility != "" {
			// Rare (kept at a link to kipitid): its participants decide too.
			h, err := s.find(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			ok, err := s.visible(ctx, viewer, h)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		out = append(out, t)
	}
	return out, nil
}
