package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
)

// OIDC is signing in at an OpenID Connect provider (kipitid).
type OIDC struct {
	// Issuer is the provider's issuer URL, "" when there is none: subjects are unique at it.
	Issuer string
	// LocalOff turns passwords off: the provider is the only way in, so its bans and sign-outs hold here too.
	LocalOff bool
}

// Identity is someone the provider vouched for, from its ID token.
type Identity struct {
	Subject, Email, Name string
	// Admin is what the provider's groups say: it holds for this sign-in's session.
	Admin   bool
	IDToken string
	// AuthTime is when the provider last checked who signs in: zero when it doesn't say.
	AuthTime time.Time
}

// reauthWindow is how long after the provider checked who signed in an account it signs in may delete itself.
const reauthWindow = 10 * time.Minute

// OIDCIssuer is the provider people sign in at, "" when there is none.
func (s *Service) OIDCIssuer() string { return s.oidc.Issuer }

// ConnectKipitid makes the accounts kipitid signs in those of its world: linking one pushes its friendships to
// kipitid with linked, which no session of it waits less for, and deleting one only leaves kipitrek.
func (s *Service) ConnectKipitid(linked func(ctx context.Context, userID uuid.UUID) error) {
	s.linked = linked
}

// Kipitid reports whether the provider is kipitid, whose world's people and friendships the app keeps.
func (s *Service) Kipitid() bool { return s.linked != nil }

// LocalLogin reports whether passwords sign in.
func (s *Service) LocalLogin() bool { return !s.oidc.LocalOff }

func (s *Service) localLoginOff() error {
	if s.oidc.LocalOff {
		return domain.ErrLocalLoginOff
	}
	return nil
}

// SignInOIDC signs in the user the provider knows as id.Subject, creating them on their first sign-in, and returns
// a new session. A first sign-in with the email of an account made here returns ErrLinkRequired: the provider doesn't
// verify emails, so the person proves the account is theirs with LinkOIDC.
func (s *Service) SignInOIDC(ctx context.Context, id Identity) (string, *domain.Session, error) {
	if id.Subject == "" {
		return "", nil, domain.ErrOIDCAccount
	}
	u, err := s.users.GetBySubject(ctx, s.oidc.Issuer, id.Subject)
	if errors.Is(err, domain.ErrNotFound) {
		u, err = s.createOIDCUser(ctx, id)
	}
	if err == nil {
		err = s.kipitidRefuses(ctx, u, id)
	}
	if err == nil && !u.Joined() {
		err = s.joinOIDCUser(ctx, u, id)
	}
	if err != nil {
		return "", nil, err
	}
	return s.startOIDCSession(ctx, u, id)
}

// freeEmail is id's email, unless an account here has it: one made here needs the link step first.
func (s *Service) freeEmail(ctx context.Context, id Identity) (string, error) {
	email := normalizeEmail(id.Email)
	if validateEmail(email) != nil {
		return "", domain.ErrOIDCAccount
	}
	// kipitid doesn't verify emails: these sign-ins can probe which emails have an account here, or take one first.
	ip := domain.ClientFrom(ctx).IP
	if existing, err := s.users.GetByEmail(ctx, email); err == nil {
		if existing.Subject == "" {
			slog.Info("sign-in provider sign-in needs a link", "user", existing.ID, "subject", id.Subject, "ip", ip)
			return "", domain.ErrLinkRequired
		}
		slog.Info("sign-in provider sign-in refused: email taken", "user", existing.ID, "subject", id.Subject, "ip", ip)
		return "", domain.ErrOIDCEmailTaken
	} else if !errors.Is(err, domain.ErrNotFound) {
		return "", err
	}
	return email, nil
}

// joinOIDCUser is the first sign-in here of a person of kipitid's world, whom the sync made a user for already.
func (s *Service) joinOIDCUser(ctx context.Context, u *domain.User, id Identity) error {
	email, err := s.freeEmail(ctx, id)
	if err != nil {
		return err
	}
	now := s.now()
	switch err := s.users.Join(ctx, u.ID, email, now); {
	case errors.Is(err, domain.ErrEmailTaken):
		return domain.ErrOIDCEmailTaken
	case errors.Is(err, domain.ErrConflict): // joined at once in another sign-in
	case err != nil:
		return err
	}
	u.Email, u.CreatedAt = email, now
	slog.Info("joined from kipitid", "user", u.ID, "subject", id.Subject, "ip", domain.ClientFrom(ctx).IP)
	return nil
}

func (s *Service) createOIDCUser(ctx context.Context, id Identity) (*domain.User, error) {
	email, err := s.freeEmail(ctx, id)
	if err != nil {
		return nil, err
	}
	ip := domain.ClientFrom(ctx).IP
	u := &domain.User{ID: uuid.New(), Email: email, Name: truncateRunes(strings.TrimSpace(id.Name), account.MaxNameLength),
		Visibility: social.VisibilityPrivate, Issuer: s.oidc.Issuer, Subject: id.Subject, IsAdmin: id.Admin, CreatedAt: s.now()}
	err = s.users.Create(ctx, u)
	if errors.Is(err, domain.ErrEmailTaken) {
		// Signed in twice at once (the other made the user), or the email got an account since.
		if u, err := s.users.GetBySubject(ctx, s.oidc.Issuer, id.Subject); err == nil {
			return u, nil
		}
		return nil, domain.ErrOIDCEmailTaken
	}
	if err != nil {
		return nil, err
	}
	slog.Info("account created by the sign-in provider", "user", u.ID, "subject", id.Subject, "ip", ip)
	return u, nil
}

// LinkOIDC links the account made here with id's email to the provider's id, once its password proves it is the
// person's (a verified email or not), and signs them in. The account then signs in at the provider only. Wrong passwords count against the
// sign-in limits, as Login's do.
func (s *Service) LinkOIDC(ctx context.Context, id Identity, password string) (string, *domain.Session, error) {
	if id.Subject == "" {
		return "", nil, domain.ErrOIDCAccount
	}
	u, err := s.users.GetByEmail(ctx, normalizeEmail(id.Email))
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil, domain.ErrLinkExpired
	}
	if err != nil {
		return "", nil, err
	}
	if u.Subject != "" {
		if u.Issuer == s.oidc.Issuer && u.Subject == id.Subject { // linked by a try kipitid failed: signing in finishes it
			return s.startOIDCSession(ctx, u, id)
		}
		return "", nil, domain.ErrLinkExpired // linked since the sign-in was held: signing in again at the provider finds it
	}
	// The person kipitid's sync made a user for: what kipitid says of them refuses the link before it happens.
	if p, err := s.users.GetBySubject(ctx, s.oidc.Issuer, id.Subject); err == nil {
		if err := s.kipitidRefuses(ctx, p, id); err != nil {
			return "", nil, err
		}
	} else if !errors.Is(err, domain.ErrNotFound) {
		return "", nil, err
	}
	// No verified email needed: the password proves the account, and kipitid signs it in from now on. A verification
	// sent now could never be followed with local login off.
	if err := s.checkPassword(u, password); err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			slog.Info("wrong password to link an account", "user", u.ID, "subject", id.Subject, "ip", domain.ClientFrom(ctx).IP)
		}
		return "", nil, err
	}
	// Connected, the link owes kipitid the account's friendships (Linked): kept until it took them, as undoing the
	// link would make a retry push friendships kipitid removed since.
	owes := s.linked != nil
	err = s.users.LinkSubject(ctx, u.ID, s.oidc.Issuer, id.Subject, owes)
	if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrNotFound) {
		return "", nil, domain.ErrLinkExpired
	}
	if err != nil {
		return "", nil, err
	}
	// Re-read: the link took over the person's user, and what kipitid said of them.
	if u, err = s.users.GetByID(ctx, u.ID); err != nil {
		return "", nil, err
	}
	// Whoever else had the password is out: the provider signs the account in from now on.
	if err := s.sessions.DeleteByUserID(ctx, u.ID); err != nil {
		return "", nil, err
	}
	slog.Info("account linked to the sign-in provider", "user", u.ID, "issuer", s.oidc.Issuer, "subject", id.Subject,
		"ip", domain.ClientFrom(ctx).IP)
	return s.startOIDCSession(ctx, u, id)
}

// startOIDCSession signs u in with what the provider said at this sign-in: its admin, its ID token, and when it last
// checked who signs in.
func (s *Service) startOIDCSession(ctx context.Context, u *domain.User, id Identity) (string, *domain.Session, error) {
	if u.BannedAt != nil {
		return "", nil, &domain.BannedError{Reason: u.BanReason}
	}
	if err := s.kipitidRefuses(ctx, u, id); err != nil {
		return "", nil, err
	}
	if u.ImportOwed && s.linked != nil {
		if err := s.linked(ctx, u.ID); err != nil {
			slog.Warn("kipitid didn't take a linked account's friendships: no session until it does", "user", u.ID, "err", err)
			return "", nil, err
		}
		if err := s.users.Settled(ctx, u.ID); err != nil {
			return "", nil, err
		}
		u.ImportOwed = false
	}
	if u.IsAdmin != id.Admin {
		if err := s.users.SetAdmin(ctx, u.ID, id.Admin); err != nil {
			return "", nil, err
		}
		u.IsAdmin = id.Admin
		slog.Info("admin set by the sign-in provider's groups", "user", u.ID, "admin", id.Admin, "ip", domain.ClientFrom(ctx).IP)
	}
	authAt := s.authAt(id)
	return s.newSession(ctx, domain.Session{UserID: u.ID, IDToken: id.IDToken, AuthAt: &authAt, Admin: id.Admin})
}

// authAt is when the provider last checked who signs in: no auth time counts as checked now, and one ahead of our
// clock as now, never fresh for longer.
func (s *Service) authAt(id Identity) time.Time {
	at := s.now()
	if !id.AuthTime.IsZero() && id.AuthTime.Before(at) {
		at = id.AuthTime
	}
	return at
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

// checkFresh confirms a change for an account the provider signs in: the session must come from a sign-in there
// within reauthWindow.
func (s *Service) checkFresh(ctx context.Context, userID uuid.UUID, token string) error {
	sess, err := s.sessions.GetByTokenHash(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrReauthRequired
	}
	if err != nil {
		return err
	}
	if sess.UserID != userID || sess.AuthAt == nil || s.now().Sub(*sess.AuthAt) > reauthWindow {
		return domain.ErrReauthRequired
	}
	return nil
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
