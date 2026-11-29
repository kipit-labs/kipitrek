package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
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

// neverKipitid refuses to start disconnected an app that synced with issuer as kipitid: its copy of kipitid's people
// and friendships would pass for the app's own, the bans and deletions to come never arriving.
func neverKipitid(ctx context.Context, people *postgres.People, issuer string) error {
	cur, err := people.Cursor(ctx)
	if err != nil || cur == (kipitid.Cursor{}) {
		return err
	}
	slog.Error("the sign-in provider synced as kipitid before but doesn't say it is kipitid now: not starting "+
		"disconnected; check its discovery (kipitid_changes_endpoint), or delete its row of kipitid_cursors to go on "+
		"without kipitid", "issuer", issuer)
	return fmt.Errorf("%s was kipitid and isn't any more", issuer)
}

// profiles sends the profile settings, and what a linked account owes, to kipitid, through the puller, which pulls
// them back.
type profiles struct{ p *kipitid.Puller }

// PushProfile sends u's profile from before. When kipitid refuses it (a name too long for it), the visibility still
// goes, so kipitid shows u to no more people than u chose.
func (k profiles) PushProfile(ctx context.Context, u *domain.User) error {
	req := kipitid.ProfileRequest{Visibility: &u.Visibility}
	if u.Name != "" {
		req.Name = &u.Name
	}
	if u.Language != "" {
		l := string(u.Language)
		req.Language = &l
	}
	_, err := k.p.UpdateProfile(ctx, u.ID.String(), req)
	var refused *kipitid.APIError
	if errors.As(err, &refused) && (req.Name != nil || req.Language != nil) {
		slog.Warn("kipitid refused an account's profile from before: sending its visibility only", "user", u.ID, "err", err)
		_, err = k.p.UpdateProfile(ctx, u.ID.String(), kipitid.ProfileRequest{Visibility: &u.Visibility})
	}
	return err
}

func (k profiles) Linked(ctx context.Context, id uuid.UUID) error {
	_, err := k.p.Linked(ctx, id.String())
	return err
}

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
