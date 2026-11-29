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
	if err != nil {
		return "", nil, err
	}
	return s.startOIDCSession(ctx, u, id)
}

func (s *Service) createOIDCUser(ctx context.Context, id Identity) (*domain.User, error) {
	email := normalizeEmail(id.Email)
	if validateEmail(email) != nil {
		return nil, domain.ErrOIDCAccount
	}
	// kipitid doesn't verify emails: these sign-ins can probe which emails have an account here, or take one first.
	ip := domain.ClientFrom(ctx).IP
	if existing, err := s.users.GetByEmail(ctx, email); err == nil {
		if existing.Subject == "" {
			slog.Info("sign-in provider sign-in needs a link", "user", existing.ID, "subject", id.Subject, "ip", ip)
			return nil, domain.ErrLinkRequired
		}
		slog.Info("sign-in provider sign-in refused: email taken", "user", existing.ID, "subject", id.Subject, "ip", ip)
		return nil, domain.ErrOIDCEmailTaken
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	u := &domain.User{ID: uuid.New(), Email: email, Name: truncateRunes(strings.TrimSpace(id.Name), account.MaxNameLength),
		Visibility: social.VisibilityPrivate, Issuer: s.oidc.Issuer, Subject: id.Subject, IsAdmin: id.Admin, CreatedAt: s.now()}
	err := s.users.Create(ctx, u)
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
	if u.Subject != "" { // linked since the sign-in was held: signing in again at the provider finds it
		return "", nil, domain.ErrLinkExpired
	}
	// No verified email needed: the password proves the account, and kipitid signs it in from now on. A verification
	// sent now could never be followed with local login off.
	if err := s.checkPassword(u, password); err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			slog.Info("wrong password to link an account", "user", u.ID, "subject", id.Subject, "ip", domain.ClientFrom(ctx).IP)
		}
		return "", nil, err
	}
	err = s.users.LinkSubject(ctx, u.ID, s.oidc.Issuer, id.Subject)
	if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrNotFound) {
		return "", nil, domain.ErrLinkExpired
	}
	if err != nil {
		return "", nil, err
	}
	u.Issuer, u.Subject, u.PasswordHash = s.oidc.Issuer, id.Subject, ""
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
	if u.IsAdmin != id.Admin {
		if err := s.users.SetAdmin(ctx, u.ID, id.Admin); err != nil {
			return "", nil, err
		}
		u.IsAdmin = id.Admin
		slog.Info("admin set by the sign-in provider's groups", "user", u.ID, "admin", id.Admin, "ip", domain.ClientFrom(ctx).IP)
	}
	// No auth time counts as checked now, and one ahead of our clock as now: never fresh for longer.
	authAt := s.now()
	if !id.AuthTime.IsZero() && id.AuthTime.Before(authAt) {
		authAt = id.AuthTime
	}
	return s.newSession(ctx, domain.Session{UserID: u.ID, IDToken: id.IDToken, AuthAt: &authAt, Admin: id.Admin})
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
