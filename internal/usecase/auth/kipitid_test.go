package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// newKipitidEnv is the service connected to kipitid, whose link step's push linked stands for.
func newKipitidEnv(t *testing.T, linked func(ctx context.Context, userID uuid.UUID) error) *testEnv {
	t.Helper()
	e := newOIDCEnv(t, false)
	e.svc.ConnectKipitid(linked)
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
	u := e.registerVerified(t, "ana@example.com", "password123")
	if _, _, err := e.svc.LinkOIDC(ctx, ana, "password123"); !errors.Is(err, fail) {
		t.Fatalf("link = %v", err)
	}
	if u.Subject != "" || u.PasswordHash != "h:password123" || len(e.sessions.byHash) != 1 {
		t.Errorf("linked anyway: %+v, %d sessions", u, len(e.sessions.byHash))
	}
	fail = nil
	if _, _, err := e.svc.LinkOIDC(ctx, ana, "password123"); err != nil {
		t.Fatal(err)
	}
	if u.Subject != ana.Subject || len(pushed) != 2 || pushed[1] != u.ID {
		t.Errorf("account %+v, pushed %v", u, pushed)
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
