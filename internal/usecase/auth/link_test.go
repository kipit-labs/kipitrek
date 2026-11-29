package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// A first sign-in at the provider with the email of an account made here never makes or links an account: the
// provider doesn't verify emails, so the person must prove the account is theirs first.
func TestSignInOIDCNeedsLink(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	e.registerVerified(t, "ana@example.com", "password123")
	if _, _, err := e.svc.SignInOIDC(ctx, ana); !errors.Is(err, domain.ErrLinkRequired) {
		t.Fatalf("sign-in = %v", err)
	}
	u, _ := e.users.GetByEmail(ctx, "ana@example.com")
	if len(e.users.byID) != 1 || u.Subject != "" || len(e.sessions.byHash) != 1 {
		t.Errorf("users %+v, %d sessions", e.users.byID, len(e.sessions.byHash))
	}
}

// Linking takes the old account's password, once: the account then signs in at the provider only, with what the
// provider said at that sign-in.
func TestLinkOIDC(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	ago := now.Add(-time.Minute)
	for _, tc := range []struct {
		name     string
		setup    func(e *testEnv, u *domain.User)
		id       Identity
		password string
		want     error
	}{
		{name: "the right password", password: "password123"},
		{name: "a wrong password", password: "not my password", want: domain.ErrInvalidCredentials},
		{name: "no subject", id: Identity{Email: "ana@example.com"}, password: "password123", want: domain.ErrOIDCAccount},
		{name: "the account is gone", password: "password123", want: domain.ErrLinkExpired,
			setup: func(e *testEnv, u *domain.User) { delete(e.users.byID, u.ID) }},
		{name: "the account was linked since", password: "password123", want: domain.ErrLinkExpired,
			setup: func(_ *testEnv, u *domain.User) { u.Issuer, u.Subject = issuer, "sub-eve" }},
		{name: "a pending invite", password: "password123", want: domain.ErrInvalidCredentials,
			setup: func(_ *testEnv, u *domain.User) { u.PasswordHash, u.InvitedAt = "h:unknown", &ago }},
		// The password proves the account, and kipitid is who signs in from now on: no verification needed or sent.
		{name: "an unverified email", password: "password123",
			setup: func(_ *testEnv, u *domain.User) { u.EmailVerifiedAt = nil }},
		{name: "a banned account", password: "password123", want: &domain.BannedError{},
			setup: func(_ *testEnv, u *domain.User) { u.BannedAt = &ago }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			e := newOIDCEnv(t, false)
			e.svc.now = func() time.Time { return now }
			u := e.registerVerified(t, "ana@example.com", "password123")
			if tc.setup != nil {
				tc.setup(e, u)
			}
			id := tc.id
			if id == (Identity{}) {
				id = ana
				id.Admin, id.AuthTime = true, ago
			}
			sessions := len(e.sessions.byHash)
			token, sess, err := e.svc.LinkOIDC(ctx, id, tc.password)
			var be *domain.BannedError
			if banned := errors.As(tc.want, new(*domain.BannedError)); banned && !errors.As(err, &be) || !banned && !errors.Is(err, tc.want) {
				t.Fatalf("link = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if len(e.sessions.byHash) != sessions || (u.Subject == ana.Subject) {
					t.Errorf("linked anyway: %+v, %d sessions", u, len(e.sessions.byHash))
				}
				return
			}
			if u.Subject != ana.Subject || u.Issuer != issuer || !u.IsAdmin || u.PasswordHash != "" {
				t.Errorf("account = %+v", u)
			}
			if sess.IDToken != ana.IDToken || !sess.Admin || sess.AuthAt == nil || !sess.AuthAt.Equal(ago) {
				t.Errorf("session = %+v", sess)
			}
			if me, err := e.svc.Authenticate(ctx, token); err != nil || me.ID != u.ID {
				t.Errorf("signed in as %+v, %v", me, err)
			}
			// Every session from before (its password's) ended: whoever had the password is out.
			if len(e.sessions.byHash) != 1 {
				t.Errorf("%d sessions after linking, want only the new one", len(e.sessions.byHash))
			}
			// From now on the provider signs it in, and only the provider.
			if _, _, err := e.svc.SignInOIDC(ctx, ana); err != nil {
				t.Errorf("next sign-in at the provider = %v", err)
			}
			if _, _, err := e.svc.Login(ctx, "ana@example.com", "password123"); !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Errorf("password sign-in = %v", err)
			}
		})
	}
}

// With local login off, linking still takes the old password: it is how existing accounts move to the provider.
func TestLinkOIDCLocalLoginOff(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	e.registerVerified(t, "ana@example.com", "password123")
	off := newOIDCEnv(t, true)
	off.svc.users, off.svc.sessions = e.users, e.sessions
	if _, _, err := off.svc.LinkOIDC(ctx, ana, "password123"); err != nil {
		t.Errorf("link = %v", err)
	}
}

// linkRace links the account to someone else, or gives the subject an account, just before the link writes, as a
// sign-in running alongside would.
type linkRace struct {
	*fakeUsers
	before func(f *fakeUsers, id uuid.UUID)
}

func (r *linkRace) LinkSubject(ctx context.Context, id uuid.UUID, iss, subject string, owes bool) error {
	r.before(r.fakeUsers, id)
	return r.fakeUsers.LinkSubject(ctx, id, iss, subject, owes)
}

// A link that loses a race to another one starts no session and links nothing.
func TestLinkOIDCRace(t *testing.T) {
	for name, before := range map[string]func(f *fakeUsers, id uuid.UUID){
		"the account linked to another subject": func(f *fakeUsers, id uuid.UUID) {
			_ = f.LinkSubject(context.Background(), id, issuer, "sub-eve", false)
		},
		"the subject made an account": func(f *fakeUsers, _ uuid.UUID) {
			_ = f.Create(context.Background(), &domain.User{ID: uuid.New(), Email: "ana2@example.com", Issuer: issuer, Subject: ana.Subject})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newOIDCEnv(t, false)
			u := e.registerVerified(t, "ana@example.com", "password123")
			e.svc.users = &linkRace{fakeUsers: e.users, before: before}
			sessions := len(e.sessions.byHash)
			if _, _, err := e.svc.LinkOIDC(context.Background(), ana, "password123"); !errors.Is(err, domain.ErrLinkExpired) {
				t.Fatalf("link = %v", err)
			}
			if u.Subject == ana.Subject || len(e.sessions.byHash) != sessions {
				t.Errorf("account %+v, %d sessions", u, len(e.sessions.byHash))
			}
		})
	}
}

// With local login off and email set up, an account that never verified its email still links: linking sends no
// verification, which it could never follow (verifying refuses with passwords off).
func TestLinkOIDCUnverifiedLocalLoginOff(t *testing.T) {
	ctx := context.Background()
	e := newOIDCEnv(t, false)
	u, err := e.svc.Register(ctx, "ana@example.com", "password123", "")
	if err != nil {
		t.Fatal(err)
	}
	off := newOIDCEnv(t, true)
	off.svc.users, off.svc.sessions, off.svc.verifications, off.svc.mailer = e.users, e.sessions, e.verifications, e.mailer
	sent := len(e.mailer.sent)
	if _, _, err := off.svc.LinkOIDC(ctx, ana, "password123"); err != nil {
		t.Fatalf("link = %v", err)
	}
	if u.Subject != ana.Subject || len(e.mailer.sent) != sent {
		t.Errorf("account %+v, %d emails sent", u, len(e.mailer.sent)-sent)
	}
}
