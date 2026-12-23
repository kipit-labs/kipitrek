package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// issuerWait is how long the start waits for the provider, as kipitfit does: kipitiny gives an app 3 minutes to be ready.
const issuerWait = 2 * time.Minute

// waitForIssuer asks the provider whether it is kipitid (probe) until it answers, for issuerWait at most: what the app
// serves depends on it.
func waitForIssuer(ctx context.Context, probe func(context.Context) (bool, error)) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, issuerWait)
	defer cancel()
	for {
		on, err := probe(ctx)
		if err == nil {
			return on, nil
		}
		slog.Warn("sign-in provider not reachable", "err", err)
		select {
		case <-ctx.Done():
			return false, err
		case <-time.After(5 * time.Second):
		}
	}
}

// registrationWarning says what REGISTRATION_ENABLED doesn't do with a sign-in provider, "" when there is nothing to say.
func registrationWarning(cfg *config.Config) string {
	switch {
	case cfg.LocalLoginOff && cfg.RegistrationSet:
		return "REGISTRATION_ENABLED has no effect with LOCAL_LOGIN=false: who can join is up to the sign-in provider"
	case !cfg.RegistrationEnabled:
		return "REGISTRATION_ENABLED=false closes sign-up with a password only: whoever the sign-in provider lets in can join"
	}
	return ""
}

// neverKipitid refuses to start disconnected an app that synced with issuer as kipitid: its copy of kipitid's people
// and friendships would pass for the app's own, the bans and deletions to come never arriving.
func neverKipitid(ctx context.Context, people *postgres.People, issuer string) error {
	cur, err := people.Cursor(ctx)
	if err != nil || cur == (kipitid.Cursor{}) {
		return err
	}
	slog.Error("the sign-in provider synced as kipitid before but doesn't say it is kipitid now: not starting "+
		"disconnected; check its discovery (kipitid_changes_endpoint), or leave kipitid and keep everyone: "+
		"kipitrek leave-kipitid <email of the admin to be>", "issuer", issuer)
	return fmt.Errorf("%s was kipitid and isn't any more", issuer)
}

// stillOnKipitid refuses to start without a provider an app that synced with kipitid and didn't leave it, as
// neverKipitid.
func stillOnKipitid(ctx context.Context, db *gorm.DB) error {
	var issuers []string
	if err := db.WithContext(ctx).Model(&postgres.KipitidCursorModel{}).Order("issuer").Pluck("issuer", &issuers).Error; err != nil {
		return err
	}
	for _, i := range issuers {
		if !accounts.IsLeftIssuer(i) {
			return fmt.Errorf("this database holds the people and friendships of kipitid at %s: it runs connected to it only, "+
				"until it leaves. To leave and keep everyone, set the OIDC_* settings back and run: "+
				"kipitrek leave-kipitid <email of the admin to be>", i)
		}
	}
	return nil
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

// kipitidFriends is kipitid's friend and block actions, except with an account made here and not linked, which kipitid
// doesn't know: ending a friendship from before with it, and blocks, are the app's own.
type kipitidFriends struct {
	*kipitid.Friends
	local  *social.Service
	people *postgres.People
}

func (f kipitidFriends) RemoveFriend(ctx context.Context, viewerID, otherID string) error {
	svc, err := f.holder(ctx, viewerID, otherID)
	if err != nil {
		return err
	}
	return svc.RemoveFriend(ctx, viewerID, otherID)
}

func (f kipitidFriends) Block(ctx context.Context, viewerID, otherID string) error {
	svc, err := f.holder(ctx, viewerID, otherID)
	if err != nil {
		return err
	}
	return svc.Block(ctx, viewerID, otherID)
}

func (f kipitidFriends) Unblock(ctx context.Context, viewerID, otherID string) error {
	svc, err := f.holder(ctx, viewerID, otherID)
	if err != nil {
		return err
	}
	return svc.Unblock(ctx, viewerID, otherID)
}

// holder is who holds what is between a and b: kipitid, or the app when one of them isn't linked.
func (f kipitidFriends) holder(ctx context.Context, a, b string) (socialhttp.Service, error) {
	for _, id := range []string{a, b} {
		if _, err := f.people.Subject(ctx, id); errors.Is(err, social.ErrNotFound) {
			return f.local, nil
		} else if err != nil {
			return nil, err
		}
	}
	return f.Friends, nil
}
