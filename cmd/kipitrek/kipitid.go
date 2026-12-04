package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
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

// kipitidWorld is kipitid's world as the accounts module's accounts.Kipitid: the puller, and the store's people the
// sync made, handed over to the accounts linked here.
type kipitidWorld struct {
	p *kipitid.Puller
	*postgres.Accounts
}

// Linked pushes the account's friendships to kipitid, then pulls: the client pulls only when the push merged
// something, and kipitid's profile must reach the account while its link is still owed. The store's hand over
// already moved the friendships of the person the sync had made onto the account.
func (k kipitidWorld) Linked(ctx context.Context, userID string) error {
	if _, err := k.p.Linked(ctx, userID); err != nil {
		return err
	}
	return k.p.Sync(ctx)
}

// Synced is kipitid's last sign-out everywhere and ban, as the sync wrote them on u.
func (kipitidWorld) Synced(u domain.User) (*time.Time, bool) {
	return u.SessionsRevokedAt, u.KipitidBanned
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
