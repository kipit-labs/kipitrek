package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// newKipitidEnv is the service connected to kipitid, whose link step's push linked stands for.
func newKipitidEnv(t *testing.T, linked func(ctx context.Context, userID uuid.UUID) error) *testEnv {
	t.Helper()
	e := newOIDCEnv(t, false)
	e.svc.ConnectKipitid(&fakeKipitid{linked: linked})
	if !e.svc.Kipitid() {
		t.Fatal("not connected")
	}
	return e
}

// person adds someone of kipitid's world the sync made a user for, not on kipitrek yet.
func (e *testEnv) person(id Identity) *domain.User {
	u := &domain.User{ID: uuid.New(), Name: id.Name, Visibility: social.VisibilityFriends, Issuer: issuer, Subject: id.Subject}
	e.users.byID[u.ID] = u
	return u
}

// A person the sync made a user for signs in to that user, which is on kipitrek from then on; one with the email of
// an account made here links that account first.
func TestSignInOIDCJoins(t *testing.T) {
	ctx := context.Background()
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	if newOIDCEnv(t, false).svc.Kipitid() {
		t.Error("connected without ConnectKipitid")
	}
	p := e.person(ana)
	token, _, err := e.svc.SignInOIDC(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	if me, err := e.svc.Authenticate(ctx, token); err != nil || me.ID != p.ID || me.Email != "ana@example.com" || !me.Joined() {
		t.Errorf("signed in as %+v, %v", me, err)
	}
	if p.CreatedAt.IsZero() {
		t.Errorf("joined at %v", p.CreatedAt)
	}

	bo := Identity{Subject: "sub-bo", Email: "bo@example.com"}
	e.person(bo)
	e.registerVerified(t, "bo@example.com", "password123")
	if _, _, err := e.svc.SignInOIDC(ctx, bo); !errors.Is(err, domain.ErrLinkRequired) {
		t.Errorf("Bo with an account here = %v", err)
	}
	cy := Identity{Subject: "sub-cy", Email: "not an email"}
	e.person(cy)
	if _, _, err := e.svc.SignInOIDC(ctx, cy); !errors.Is(err, domain.ErrOIDCAccount) {
		t.Errorf("no email = %v", err)
	}
}

// Linking pushes the account's friendships to kipitid; when that fails, nothing is linked and the person tries again.
func TestLinkOIDCPushesFriendships(t *testing.T) {
	ctx := context.Background()
	fail := errors.New("kipitid is down")
	var pushed []uuid.UUID
	e := newKipitidEnv(t, func(_ context.Context, id uuid.UUID) error {
		pushed = append(pushed, id)
		return fail
	})
	e.registerVerified(t, "first@example.com", "password123") // the admin
	u := e.registerVerified(t, "ana@example.com", "password123")
	sessions := func() int {
		ss, _ := e.sessions.ListByUserID(ctx, u.ID, time.Now())
		return len(ss)
	}
	admin := ana
	admin.Admin = true
	if _, _, err := e.svc.LinkOIDC(ctx, admin, "password123"); !errors.Is(err, fail) {
		t.Fatalf("link = %v", err)
	}
	// Kept linked, the password no use, but no session nor admin until kipitid took the friendships.
	if u.Subject != ana.Subject || u.PasswordHash != "" || !u.ImportOwed || u.IsAdmin || sessions() != 0 {
		t.Errorf("after the failed push: %+v, %d sessions", u, sessions())
	}
	if _, _, err := e.svc.SignInOIDC(ctx, admin); !errors.Is(err, fail) || u.IsAdmin || sessions() != 0 {
		t.Errorf("signing in while kipitid is down: %v, %+v, %d sessions", err, u, sessions())
	}
	fail = nil
	if _, _, err := e.svc.LinkOIDC(ctx, admin, "anything"); err != nil {
		t.Fatalf("retrying the held sign-in: %v", err)
	}
	if u.ImportOwed || !u.IsAdmin || len(pushed) != 3 || pushed[2] != u.ID || sessions() != 1 {
		t.Errorf("account %+v, pushed %v", u, pushed)
	}
	if _, _, err := e.svc.SignInOIDC(ctx, admin); err != nil || len(pushed) != 3 {
		t.Errorf("signing in once settled: %v, pushed %v", err, pushed)
	}
}

// Connected, deleting an account kipitid signs in leaves kipitrek: the person stays, as not on kipitrek; one made
// here is deleted.
func TestDeleteAccountLeaves(t *testing.T) {
	ctx := context.Background()
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	token, _, err := e.svc.SignInOIDC(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	me, _ := e.users.GetByEmail(ctx, "ana@example.com")
	if err := e.svc.DeleteAccount(ctx, me.ID, token, ""); err != nil {
		t.Fatal(err)
	}
	if left := e.users.byID[me.ID]; left == nil || left.Joined() || left.Subject != ana.Subject {
		t.Errorf("left: %+v", left)
	}
	local := e.registerVerified(t, "bo@example.com", "password123")
	if err := e.svc.DeleteAccount(ctx, local.ID, "", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, kept := e.users.byID[local.ID]; kept {
		t.Error("an account made here stayed")
	}
}

// A sign-in that read the user just before the sync stored a ban or a sign-out everywhere, and saved its session
// after the sync ended the others, stays refused, and goes: lifting the ban doesn't bring it back. One from a sign-in
// at kipitid since still holds.
func TestKipitidRevokedSessionRacingTheSync(t *testing.T) {
	ctx := context.Background()
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	p := e.person(ana)
	signedIn := ana
	signedIn.AuthTime = time.Now().Add(-time.Minute)
	token, sess, err := e.svc.SignInOIDC(ctx, signedIn)
	if err != nil {
		t.Fatal(err)
	}
	revoked := signedIn.AuthTime.Add(time.Second) // the ban at kipitid, after the sign-in there
	p.KipitidBanned, p.SessionsRevokedAt = true, &revoked
	if _, err := e.svc.Authenticate(ctx, token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("while banned: %v", err)
	}
	p.KipitidBanned = false
	if _, err := e.svc.Authenticate(ctx, token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("once the ban is lifted: %v", err)
	}
	if _, kept := e.sessions.byHash[sess.TokenHash]; kept {
		t.Error("the session stayed")
	}
	fresh := ana
	fresh.AuthTime = time.Now()
	token, _, err = e.svc.SignInOIDC(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("signed in since: %v", err)
	}
}

// A ban at kipitid, or a sign-out everywhere after the sign-in, refuses its session, a held link's too: nothing is
// linked then.
func TestKipitidRefusesSessions(t *testing.T) {
	ctx := context.Background()
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	p := e.person(ana)
	p.KipitidBanned = true
	var banned *domain.BannedError
	if _, _, err := e.svc.SignInOIDC(ctx, ana); !errors.As(err, &banned) || p.Joined() {
		t.Errorf("banned at kipitid: %v, %+v", err, p)
	}
	p.KipitidBanned = false
	revoked := time.Now()
	p.SessionsRevokedAt = &revoked
	old := ana
	old.AuthTime = revoked.Add(-time.Minute)
	if _, _, err := e.svc.SignInOIDC(ctx, old); !errors.Is(err, domain.ErrLinkExpired) {
		t.Errorf("signed in before the sign-out everywhere: %v", err)
	}
	fresh := ana
	fresh.AuthTime = revoked.Add(time.Second)
	token, _, err := e.svc.SignInOIDC(ctx, fresh)
	if err != nil {
		t.Errorf("signed in again since: %v", err)
	}
	// A ban the sync brings refuses the sessions it didn't end (one racing it); its lifting lets them in again.
	p.KipitidBanned = true
	if _, err := e.svc.Authenticate(ctx, token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("session while banned at kipitid: %v", err)
	}
	p.KipitidBanned = false
	if _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("session once the ban is lifted: %v", err)
	}

	bo := Identity{Subject: "sub-bo", Email: "bo@example.com", AuthTime: revoked.Add(-time.Minute)}
	e.person(bo).SessionsRevokedAt = &revoked
	u := e.registerVerified(t, "bo@example.com", "password123")
	if _, _, err := e.svc.LinkOIDC(ctx, bo, "password123"); !errors.Is(err, domain.ErrLinkExpired) {
		t.Errorf("held link after the sign-out everywhere: %v", err)
	}
	if u.Subject != "" || u.PasswordHash == "" {
		t.Errorf("linked anyway: %+v", u)
	}
}

// An admin kipitid's groups name can leave kipitrek while others remain: the groups decide its admins, not the
// accounts made here.
func TestDeleteAccountKipitidAdminLeaves(t *testing.T) {
	ctx := context.Background()
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	e.registerVerified(t, "bo@example.com", "password123")
	admin := ana
	admin.Admin = true
	token, _, err := e.svc.SignInOIDC(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	me, _ := e.users.GetByEmail(ctx, "ana@example.com")
	if err := e.svc.DeleteAccount(ctx, me.ID, token, ""); err != nil {
		t.Errorf("leaving as kipitid's admin: %v", err)
	}
}

// The people kipitid's sync made users for aren't accounts: the first account made here is still the first.
func TestPeopleDontCloseRegistration(t *testing.T) {
	e := newKipitidEnv(t, func(context.Context, uuid.UUID) error { return nil })
	e.svc.registration = false
	e.person(ana)
	if open, err := e.svc.RegistrationOpen(context.Background()); err != nil || !open {
		t.Errorf("registration open = %v, %v", open, err)
	}
}

// What the accounts linked owe is pushed at start too: the friendships kipitid couldn't take at the link.
func TestSettleOwed(t *testing.T) {
	ctx := context.Background()
	var linked []uuid.UUID
	e := newKipitidEnv(t, func(_ context.Context, id uuid.UUID) error {
		linked = append(linked, id)
		return nil
	})
	bo := &domain.User{ID: uuid.New(), Email: "bo@example.com", Issuer: issuer, Subject: "sub-bo"}
	cy := &domain.User{ID: uuid.New(), Email: "cy@example.com", Issuer: issuer, Subject: "sub-cy", ImportOwed: true}
	for _, u := range []*domain.User{bo, cy} {
		e.users.byID[u.ID] = u
	}
	if err := e.svc.SettleOwed(ctx); err != nil {
		t.Fatal(err)
	}
	if len(linked) != 1 || linked[0] != cy.ID || cy.ImportOwed {
		t.Errorf("linked %v, Cy %+v", linked, cy)
	}
}
