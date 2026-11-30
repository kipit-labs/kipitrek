package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
)

const issuer = "https://id.example.com"

// newOIDCEnv signs in at a provider, with passwords on unless localOff.
func newOIDCEnv(t *testing.T, localOff bool) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	svc, err := NewService(e.users, e.sessions, e.verifications, e.resets, plainHasher{}, e.mailer, time.Hour, "https://app.test/", true,
		OIDC{Issuer: issuer, ClientID: "kipitrek", LocalOff: localOff})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

var ana = Identity{Subject: "sub-ana", Email: " Ana@Example.com", Name: "Ana", IDToken: "id-token-1", SID: "sid-1"}

// The first sign-in makes the user, keyed by issuer and subject; the next ones find them, whatever the email says
// now. The provider's groups set admin each time, and the session keeps the ID token for signing out, and the
// provider's session for being signed out from it.
func TestSignInOIDC(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	token, sess, err := e.svc.SignInOIDC(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	if sess.IDToken != ana.IDToken || sess.SID != ana.SID {
		t.Errorf("session = %+v", sess)
	}
	u, err := e.svc.Authenticate(ctx, token)
	if err != nil || u.Email != "ana@example.com" || u.Name != "Ana" || u.Subject != "sub-ana" || u.Issuer != issuer ||
		u.IsAdmin || u.PasswordHash != "" {
		t.Fatalf("first sign-in = %+v, %v", u, err)
	}
	again := ana
	again.Email, again.Admin, again.IDToken = "other@example.com", true, "id-token-2"
	token2, _, err := e.svc.SignInOIDC(ctx, again)
	if err != nil || len(e.users.byID) != 1 || !e.users.byID[u.ID].IsAdmin {
		t.Fatalf("second sign-in: %v, %+v", err, e.users.byID)
	}
	if me, err := e.svc.Authenticate(ctx, token2); err != nil || me.ID != u.ID || !me.IsAdmin {
		t.Errorf("admin session = %+v, %v", me, err)
	}
	if _, _, err := e.svc.SignInOIDC(ctx, ana); err != nil || e.users.byID[u.ID].IsAdmin {
		t.Errorf("admin not taken back: %+v %v", e.users.byID[u.ID], err)
	}
	if idToken, err := e.svc.Logout(ctx, token2); err != nil || idToken != "id-token-2" {
		t.Errorf("logout = %q, %v", idToken, err)
	}
	if idToken, err := e.svc.Logout(ctx, token2); err != nil || idToken != "" {
		t.Errorf("second logout = %q, %v", idToken, err)
	}
}

// Registration settings don't apply: the provider decides who has an account. A banned account stays out.
func TestSignInOIDCRefuses(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	other, _, err := e.svc.SignInOIDC(ctx, Identity{Subject: "sub-bo", Email: "bo@example.com"})
	if err != nil || other == "" {
		t.Fatal(err)
	}
	bo, _ := e.users.GetByEmail(ctx, "bo@example.com")
	now := time.Now()
	bo.BannedAt, bo.BanReason = &now, "spam"
	for name, tc := range map[string]struct {
		id   Identity
		want error
	}{
		"no email":          {Identity{Subject: "s"}, domain.ErrOIDCAccount},
		"a bad email":       {Identity{Subject: "s", Email: "Bo <bo@example.com>"}, domain.ErrOIDCAccount},
		"no subject":        {Identity{Email: "cy@example.com"}, domain.ErrOIDCAccount},
		"another's email":   {Identity{Subject: "sub-eve", Email: "bo@example.com"}, domain.ErrOIDCEmailTaken},
		"an account banned": {Identity{Subject: "sub-bo", Email: "bo@example.com"}, &domain.BannedError{}},
	} {
		_, _, err := e.svc.SignInOIDC(ctx, tc.id)
		var be *domain.BannedError
		if banned := errors.As(tc.want, new(*domain.BannedError)); banned && !errors.As(err, &be) || !banned && !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if len(e.users.byID) != 1 {
		t.Errorf("%d users", len(e.users.byID))
	}
}

// A name too long for the app is cut, not refused: the person can't fix it here.
func TestSignInOIDCLongName(t *testing.T) {
	e := newOIDCEnv(t, false)
	if _, _, err := e.svc.SignInOIDC(context.Background(), Identity{Subject: "s", Email: "bo@example.com", Name: strings.Repeat("é", 300)}); err != nil {
		t.Fatal(err)
	}
	u, _ := e.users.GetByEmail(context.Background(), "bo@example.com")
	if n := len([]rune(u.Name)); n != account.MaxNameLength {
		t.Errorf("name has %d characters", n)
	}
}

// racingUsers makes the user just before the sign-in does, as a sign-in running alongside would.
type racingUsers struct{ *fakeUsers }

func (r *racingUsers) Create(ctx context.Context, u *domain.User) error {
	twin := *u
	twin.ID = uuid.New()
	_ = r.fakeUsers.Create(ctx, &twin)
	return r.fakeUsers.Create(ctx, u)
}

// Two first sign-ins of a new person at once make one user; the second finds it.
func TestSignInOIDCRace(t *testing.T) {
	e := newOIDCEnv(t, false)
	e.svc.users = &racingUsers{e.users}
	token, _, err := e.svc.SignInOIDC(context.Background(), ana)
	if err != nil || len(e.users.byID) != 1 {
		t.Fatalf("raced sign-in: %v (%d users)", err, len(e.users.byID))
	}
	if me, err := e.svc.Authenticate(context.Background(), token); err != nil || me.Subject != ana.Subject {
		t.Errorf("signed in as %+v, %v", me, err)
	}
}

// A subject is the provider's: the same one from another issuer (a provider swapped in the config) is someone else.
func TestSignInOIDCIssuer(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	other := &domain.User{ID: uuid.New(), Email: "someone@other.example", Issuer: "https://other.example", Subject: ana.Subject}
	if err := e.users.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	token, _, err := e.svc.SignInOIDC(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	if me, _ := e.svc.Authenticate(ctx, token); me.ID == other.ID || me.Issuer != issuer {
		t.Errorf("signed in as %+v", me)
	}
}

// The provider's admin is the session's, not the account's: kipitid makes someone admin only after a second
// factor, so a session signed in with a password only stays a member while another is admin. An account made here
// is admin by its own flag.
func TestAuthenticateOIDCAdmin(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		subject              string
		userAdmin, sessAdmin bool
		want                 bool
	}{
		{name: "local admin", userAdmin: true, want: true},
		{name: "local member", sessAdmin: true},
		{name: "provider admin, admin session", subject: "s", userAdmin: true, sessAdmin: true, want: true},
		{name: "provider admin, member session", subject: "s", userAdmin: true},
		{name: "provider member, admin session", subject: "s", sessAdmin: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			e := newOIDCEnv(t, false)
			u := &domain.User{ID: uuid.New(), Email: "a@example.com", Issuer: issuer, Subject: tc.subject, IsAdmin: tc.userAdmin}
			_ = e.users.Create(ctx, u)
			sess := &domain.Session{TokenHash: hashToken("tok"), UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour),
				LastUsedAt: time.Now(), Admin: tc.sessAdmin}
			if tc.subject != "" { // the provider's sessions are signed in there
				sess.IDToken = "id-token"
			}
			_ = e.sessions.Create(ctx, sess)
			me, err := e.svc.Authenticate(ctx, "tok")
			if err != nil || me.IsAdmin != tc.want {
				t.Errorf("admin = %v, %v; want %v", me.IsAdmin, err, tc.want)
			}
			if e.users.byID[u.ID].IsAdmin != tc.userAdmin {
				t.Error("the stored account changed")
			}
		})
	}
}

// With local login off, the provider is the only way in: no sign-up, password, verification link, invite or reset.
func TestLocalLoginOff(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, true)
	if open, err := e.svc.RegistrationOpen(ctx); err != nil || open || e.svc.LocalLogin() || e.svc.OIDCIssuer() != issuer ||
		e.svc.OIDCClientID() != "kipitrek" {
		t.Fatalf("open = %v, %v; local %v", open, err, e.svc.LocalLogin())
	}
	if _, _, err := e.svc.SignInOIDC(ctx, Identity{Subject: "s", Email: "admin@example.com", Admin: true}); err != nil {
		t.Fatal(err)
	}
	admin, _ := e.users.GetByEmail(ctx, "admin@example.com")
	for name, call := range map[string]func() error{
		"register":      func() error { _, err := e.svc.Register(ctx, "b@example.com", "password123", ""); return err },
		"login":         func() error { _, _, err := e.svc.Login(ctx, "admin@example.com", "password123"); return err },
		"verify":        func() error { _, _, err := e.svc.VerifyEmail(ctx, "token"); return err },
		"forgot":        func() error { return e.svc.RequestPasswordReset(ctx, "admin@example.com") },
		"reset":         func() error { _, _, err := e.svc.ResetPassword(ctx, "token", "password123"); return err },
		"invite":        func() error { _, _, _, err := e.svc.Invite(ctx, "c@example.com", "", "", false); return err },
		"password link": func() error { _, _, err := e.svc.PasswordLink(ctx, admin.ID, false); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrLocalLoginOff) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Local login on, passwords sign in next to the provider.
func TestLocalLoginOn(t *testing.T) {
	e := newOIDCEnv(t, false)
	if open, err := e.svc.RegistrationOpen(context.Background()); err != nil || !open || !e.svc.LocalLogin() {
		t.Fatalf("open = %v, %v", open, err)
	}
	if _, err := e.svc.Register(context.Background(), "b@example.com", "password123", ""); err != nil {
		t.Error(err)
	}
}

// An account the provider signs in signs in only there, local login on too: someone who made it with another
// person's email at kipitid can't hand it to them through a reset here, nor use a password set some other way.
func TestOIDCAccountNoLocalLogin(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	if _, _, err := e.svc.SignInOIDC(ctx, ana); err != nil {
		t.Fatal(err)
	}
	me, _ := e.users.GetByEmail(ctx, "ana@example.com")
	if err := e.svc.RequestPasswordReset(ctx, "ana@example.com"); err != nil {
		t.Errorf("forgot = %v, want the same answer as for anyone", err)
	}
	if len(e.mailer.sent) != 0 || len(e.resets.byUser) != 0 {
		t.Errorf("sent %+v, resets %+v", e.mailer.sent, e.resets.byUser)
	}
	// A reset link from before (or made any other way) sets no password either.
	_ = e.resets.Replace(ctx, &domain.PasswordReset{TokenHash: hashToken("old"), UserID: me.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if _, _, err := e.svc.ResetPassword(ctx, "old", "a long new password"); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("reset = %v", err)
	}
	if me.PasswordHash != "" {
		t.Error("the reset set a password")
	}
	me.PasswordHash = "h:a long new password"
	if _, _, err := e.svc.Login(ctx, "ana@example.com", "a long new password"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("login = %v", err)
	}
	if _, _, err := e.svc.ChangePassword(ctx, me.ID, "a long new password", "another password"); !errors.Is(err, domain.ErrAtProvider) {
		t.Errorf("change password = %v", err)
	}
	if _, _, err := e.svc.PasswordLink(ctx, me.ID, false); !errors.Is(err, domain.ErrAtProvider) {
		t.Errorf("password link = %v", err)
	}
}

// An account the provider signs in deletes itself after a fresh sign-in there, within reauthWindow of when the
// provider says the person last proved who they are, never on an old session.
func TestDeleteAccountAtProvider(t *testing.T) {
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		// authAgo is how long before the sign-in the provider last checked the person (negative: its clock is
		// ahead); later is how long after the sign-in they delete.
		authAgo, later time.Duration
		token          string // "" for the session's own
		want           error
	}{
		{name: "right after a fresh sign-in"},
		{name: "nine minutes later", later: 9 * time.Minute},
		{name: "eleven minutes later", later: 11 * time.Minute, want: domain.ErrReauthRequired},
		{name: "a sign-in on an old check at the provider", authAgo: time.Hour, want: domain.ErrReauthRequired},
		{name: "the provider's clock ahead", authAgo: -time.Hour, later: 11 * time.Minute, want: domain.ErrReauthRequired},
		{name: "a session that ended", token: "gone", want: domain.ErrReauthRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			e := newOIDCEnv(t, false)
			now := start
			e.svc.now = func() time.Time { return now }
			id := ana
			id.AuthTime = start.Add(-tc.authAgo)
			token, _, err := e.svc.SignInOIDC(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			me, _ := e.users.GetByEmail(ctx, "ana@example.com")
			if tc.token != "" {
				token = tc.token
			}
			now = start.Add(tc.later)
			if err := e.svc.DeleteAccount(ctx, me.ID, token, ""); !errors.Is(err, tc.want) {
				t.Fatalf("delete = %v, want %v", err, tc.want)
			}
			if _, kept := e.users.byID[me.ID]; kept != (tc.want != nil) {
				t.Errorf("kept: %v", kept)
			}
		})
	}
}

// Another user's fresh session doesn't confirm deleting this account.
func TestDeleteAccountAtProviderOtherSession(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	if _, _, err := e.svc.SignInOIDC(ctx, ana); err != nil {
		t.Fatal(err)
	}
	bo, _, err := e.svc.SignInOIDC(ctx, Identity{Subject: "sub-bo", Email: "bo@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	me, _ := e.users.GetByEmail(ctx, "ana@example.com")
	if err := e.svc.DeleteAccount(ctx, me.ID, bo, ""); !errors.Is(err, domain.ErrReauthRequired) {
		t.Errorf("delete = %v", err)
	}
}

// Only a sign-in at the provider (a session with its ID token) holds for an account the provider signs in, or for
// any account once local login is off: a password session from before, or one that raced the change, signs no one in.
func TestAuthenticateNeedsProviderSession(t *testing.T) {
	for _, tc := range []struct {
		name               string
		localOff, provider bool // provider: the account has a subject
		idToken            string
		want               error
	}{
		{name: "a password session"},
		{name: "a provider session", provider: true, idToken: "id-token"},
		{name: "a password session of an account linked since", provider: true, want: domain.ErrUnauthorized},
		{name: "a password session with local login off", localOff: true, want: domain.ErrUnauthorized},
		{name: "a provider session with local login off", localOff: true, provider: true, idToken: "id-token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			e := newOIDCEnv(t, tc.localOff)
			u := &domain.User{ID: uuid.New(), Email: "a@example.com", PasswordHash: "x"}
			if tc.provider {
				u.Issuer, u.Subject = issuer, "sub-a"
			}
			_ = e.users.Create(ctx, u)
			_ = e.sessions.Create(ctx, &domain.Session{TokenHash: hashToken("tok"), UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour),
				LastUsedAt: time.Now(), IDToken: tc.idToken})
			if _, err := e.svc.Authenticate(ctx, "tok"); !errors.Is(err, tc.want) {
				t.Errorf("authenticate = %v, want %v", err, tc.want)
			}
		})
	}
}
