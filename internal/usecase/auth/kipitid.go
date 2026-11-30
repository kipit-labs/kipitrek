package auth

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Kipitid is the provider when it is kipitid, whose world's people, friendships and profiles the app keeps a copy
// of: what an account linked to it owes it goes there.
type Kipitid interface {
	// Linked sends the friendships of the account just linked, which kipitid merges.
	Linked(ctx context.Context, userID uuid.UUID) error
}

// ConnectKipitid makes the accounts kipitid signs in those of its world: linking one pushes its friendships to k,
// which no session of it waits less for, it takes kipitid's profile, and deleting one only leaves kipitrek.
func (s *Service) ConnectKipitid(k Kipitid) { s.kipitid = k }

// Kipitid reports whether the provider is kipitid, whose world's people and friendships the app keeps.
func (s *Service) Kipitid() bool { return s.kipitid != nil }

// settle pushes what u owes kipitid: the friendships of an account the link step linked.
func (s *Service) settle(ctx context.Context, u *domain.User) error {
	if s.kipitid == nil || !u.ImportOwed {
		return nil
	}
	if err := s.kipitid.Linked(ctx, u.ID); err != nil {
		slog.Warn("kipitid didn't take a linked account's friendships: no session until it does", "user", u.ID, "err", err)
		return err
	}
	if err := s.users.Settled(ctx, u.ID); err != nil {
		return err
	}
	u.ImportOwed = false
	return nil
}

// SettleOwed pushes what every account owes kipitid, at start. What fails is pushed at their next sign-in, or the
// next start.
func (s *Service) SettleOwed(ctx context.Context) error {
	owed, err := s.users.ListOwed(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for i := range owed {
		errs = append(errs, s.settle(ctx, &owed[i]))
	}
	return errors.Join(errs...)
}

// kipitidRefuses is why id may not sign u in, as kipitid's sync says: banned there, or signed out everywhere since.
func (s *Service) kipitidRefuses(ctx context.Context, u *domain.User, id Identity) error {
	if u.KipitidBanned {
		return &domain.BannedError{}
	}
	if u.SessionsRevokedAt != nil && s.authAt(id).Before(*u.SessionsRevokedAt) {
		slog.Info("sign-in from before a sign-out everywhere at kipitid refused", "user", u.ID, "ip", domain.ClientFrom(ctx).IP)
		return domain.ErrLinkExpired
	}
	return nil
}
