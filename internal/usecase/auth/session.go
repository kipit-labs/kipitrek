package auth

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Login verifies credentials and returns a new opaque session token.
func (s *Service) Login(ctx context.Context, email, password string) (string, *domain.Session, error) {
	if err := s.localLoginOff(); err != nil {
		return "", nil, err
	}
	u, err := s.users.GetByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, domain.ErrNotFound) || err == nil && u.Subject != "" {
		// An account the provider signs in signs in only there, whatever password it got: checked against the
		// dummy hash, it takes as long as any other.
		_ = s.hasher.Compare(s.dummyHash, password)
		return "", nil, domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", nil, err
	}
	if err := s.checkLocalSignIn(ctx, u, password); err != nil {
		return "", nil, err
	}
	return s.startSession(ctx, u.ID)
}

// checkLocalSignIn is what a password sign-in checks: the password, then a ban, then the email verified when it must
// be (a link is sent). A wrong password says nothing of the rest.
func (s *Service) checkLocalSignIn(ctx context.Context, u *domain.User, password string) error {
	if err := s.checkPassword(u, password); err != nil {
		return err
	}
	if u.EmailVerifiedAt == nil && s.RequiresVerifiedEmail() {
		if err := s.ensureVerificationSent(ctx, u); err != nil {
			slog.Error("send verification email", "user", u.ID, "err", err)
		}
		return domain.ErrEmailNotVerified
	}
	return nil
}

// checkPassword is the password, then a ban: a wrong password says nothing of the ban.
func (s *Service) checkPassword(u *domain.User, password string) error {
	if err := s.hasher.Compare(u.PasswordHash, password); err != nil {
		return domain.ErrInvalidCredentials
	}
	if u.BannedAt != nil {
		return &domain.BannedError{Reason: u.BanReason}
	}
	return nil
}

func (s *Service) startSession(ctx context.Context, userID uuid.UUID) (string, *domain.Session, error) {
	return s.newSession(ctx, domain.Session{UserID: userID})
}

// newSession stores sess (its user, and what the provider said for one signed in there) under a new token.
func (s *Service) newSession(ctx context.Context, sess domain.Session) (string, *domain.Session, error) {
	token, err := newToken()
	if err != nil {
		return "", nil, err
	}
	now := s.now()
	client := domain.ClientFrom(ctx)
	sess.ID, sess.TokenHash = uuid.New(), hashToken(token)
	sess.UserAgent, sess.IP = truncate(client.UserAgent, maxUserAgentLength), client.IP
	sess.ExpiresAt, sess.LastUsedAt, sess.CreatedAt = now.Add(s.ttl), now, now
	if err := s.sessions.Create(ctx, &sess); err != nil {
		return "", nil, err
	}
	return token, &sess, nil
}

// Logout ends the session, and returns the provider's ID token it was signed in with ("" for any other), to sign
// out there too.
func (s *Service) Logout(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", nil
	}
	sess, err := s.sessions.GetByTokenHash(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return sess.IDToken, s.sessions.Delete(ctx, sess.TokenHash)
}

// Authenticate resolves a session token to its user.
func (s *Service) Authenticate(ctx context.Context, token string) (*domain.User, error) {
	if token == "" {
		return nil, domain.ErrUnauthorized
	}
	sess, err := s.sessions.GetByTokenHash(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !now.Before(sess.ExpiresAt) {
		_ = s.sessions.Delete(ctx, sess.TokenHash)
		return nil, domain.ErrUnauthorized
	}
	if now.Sub(sess.LastUsedAt) >= sessionTouchInterval {
		// Only informs the sessions list; not worth failing the request.
		if err := s.sessions.Touch(ctx, sess.TokenHash, now, domain.ClientFrom(ctx).IP); err != nil {
			slog.Warn("touch session", "err", err)
		}
	}
	u, err := s.users.GetByID(ctx, sess.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	// Banning, here or at kipitid, revokes sessions; this covers a ban racing a sign-in or the sync.
	if u.BannedAt != nil || u.KipitidBanned {
		return nil, domain.ErrUnauthorized
	}
	// A session saved after the sync ended the others, from a sign-in that read the user before it: it goes, or
	// lifting a ban would bring it back.
	if r := u.SessionsRevokedAt; r != nil && (sess.CreatedAt.Before(*r) || sess.AuthAt != nil && sess.AuthAt.Before(*r)) {
		_ = s.sessions.Delete(ctx, sess.TokenHash)
		return nil, domain.ErrUnauthorized
	}
	// A password's session holds only while passwords sign the account in: not once the provider does, nor with local
	// login off. Linking ends them too; this covers sessions from before a restart and a link racing a sign-in.
	if sess.IDToken == "" && (s.oidc.LocalOff || u.Subject != "") {
		return nil, domain.ErrUnauthorized
	}
	if u.Subject != "" && u.IsAdmin && !sess.Admin {
		// The provider's admin holds for the sign-in it said so at, not every session of the account.
		member := *u
		member.IsAdmin = false
		return &member, nil
	}
	return u, nil
}

// Sessions lists the user's live sessions, most recently used first, with
// the ID of the one token belongs to (uuid.Nil if none).
func (s *Service) Sessions(ctx context.Context, userID uuid.UUID, token string) ([]domain.Session, uuid.UUID, error) {
	list, err := s.sessions.ListByUserID(ctx, userID, s.now())
	if err != nil {
		return nil, uuid.Nil, err
	}
	current := uuid.Nil
	hash := hashToken(token)
	for _, sess := range list {
		if sess.TokenHash == hash {
			current = sess.ID
		}
	}
	return list, current, nil
}

// RevokeSession signs one of the user's other devices out. The session token
// belongs to is refused: signing out does that.
func (s *Service) RevokeSession(ctx context.Context, userID, id uuid.UUID, token string) error {
	if sess, err := s.sessions.GetByTokenHash(ctx, hashToken(token)); err == nil && sess.ID == id {
		return &domain.ValidationError{Field: "session", Message: "this is your current session; sign out instead", Code: "current_session"}
	}
	return s.sessions.DeleteByID(ctx, userID, id)
}

// RevokeOtherSessions signs the user out everywhere but the session of token.
func (s *Service) RevokeOtherSessions(ctx context.Context, userID uuid.UUID, token string) error {
	return s.sessions.DeleteOthers(ctx, userID, hashToken(token))
}

// PurgeExpired deletes expired sessions, verification and reset links.
func (s *Service) PurgeExpired(ctx context.Context) error {
	now := s.now()
	return errors.Join(
		s.sessions.DeleteExpired(ctx, now),
		s.verifications.DeleteExpired(ctx, now),
		s.resets.DeleteExpired(ctx, now),
	)
}
