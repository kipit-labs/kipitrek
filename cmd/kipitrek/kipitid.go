package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
)

// isKipitid asks the provider whether it is kipitid, waiting a minute at most for it to answer: what the app serves
// depends on it.
func isKipitid(ctx context.Context, c *kipitid.Client) (bool, error) {
	for attempt := 1; ; attempt++ {
		on, err := c.IsKipitid(ctx)
		if err == nil || attempt == 12 {
			return on, err
		}
		slog.Warn("sign-in provider not reachable, retrying", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// profiles sends the profile settings to kipitid, through the puller, which pulls them back.
type profiles struct{ p *kipitid.Puller }

func (k profiles) UpdateProfile(ctx context.Context, id uuid.UUID, p account.Profile) error {
	req := kipitid.ProfileRequest{Name: p.Name, Visibility: p.Visibility}
	if p.Language != nil {
		l := string(*p.Language)
		req.Language = &l
	}
	_, err := k.p.UpdateProfile(ctx, id.String(), req)
	return err
}

// kipitidFriends is kipitid's friend actions, except ending a friendship from before with an account made here and not
// linked: kipitid doesn't hold it, so it is the app's own to remove.
type kipitidFriends struct {
	*kipitid.Friends
	local  *social.Service
	people *postgres.People
}

func (f kipitidFriends) RemoveFriend(ctx context.Context, viewerID, otherID string) error {
	for _, id := range []string{viewerID, otherID} {
		if _, err := f.people.Subject(ctx, id); errors.Is(err, social.ErrNotFound) {
			return f.local.RemoveFriend(ctx, viewerID, otherID)
		} else if err != nil {
			return err
		}
	}
	return f.Friends.RemoveFriend(ctx, viewerID, otherID)
}
