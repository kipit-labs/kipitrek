//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// Users are found by their provider's issuer and subject, unique per user: a subject is only unique at its issuer.
// Accounts made here have neither, and any number of them do.
func TestUserSubject(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	users := NewUserRepository(db)
	idp, sub := "https://id.example.com", uuid.NewString()
	newUser := func(issuer, subject string) (*domain.User, error) {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", Issuer: issuer, Subject: subject, CreatedAt: time.Now()}
		err := users.Create(ctx, u)
		if err == nil {
			t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
		}
		return u, err
	}
	for range 2 {
		if _, err := newUser("", ""); err != nil {
			t.Fatalf("an account without a subject: %v", err)
		}
	}
	ana, err := newUser(idp, sub)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := users.GetBySubject(ctx, idp, sub); err != nil || got.ID != ana.ID || got.Issuer != idp || got.Subject != sub {
		t.Fatalf("by subject = %+v, %v", got, err)
	}
	if _, err := users.GetBySubject(ctx, "https://other.example", sub); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another issuer's subject: %v", err)
	}
	if _, err := users.GetBySubject(ctx, "", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("no subject: %v", err)
	}
	if _, err := newUser(idp, sub); !errors.Is(err, domain.ErrEmailTaken) {
		t.Errorf("subject reused: %v", err)
	}
	if _, err := newUser("https://other.example", sub); err != nil {
		t.Errorf("the subject at another issuer: %v", err)
	}
	if got, err := users.GetByID(ctx, ana.ID); err != nil || got.Subject != sub {
		t.Errorf("by id = %+v, %v", got, err)
	}
}

// LinkSubject links an account made here once, dropping its password: not one linked already, nor to a subject that
// has an account.
func TestUserLinkSubject(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	users := NewUserRepository(db)
	idp, sub := "https://id.example.com", uuid.NewString()
	newUser := func(subject string) *domain.User {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "x", CreatedAt: time.Now()}
		if subject != "" {
			u.Issuer, u.Subject = idp, subject
		}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
		return u
	}
	ana, bo, taken := newUser(""), newUser(""), newUser(uuid.NewString())
	if err := users.LinkSubject(ctx, ana.ID, idp, sub, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetBySubject(ctx, idp, sub); got == nil || got.ID != ana.ID || got.PasswordHash != "" {
		t.Fatalf("linked = %+v", got)
	}
	for name, tc := range map[string]struct {
		id      uuid.UUID
		subject string
		want    error
	}{
		"linked already":         {ana.ID, uuid.NewString(), domain.ErrConflict},
		"a subject with account": {bo.ID, taken.Subject, domain.ErrConflict},
		"an account gone":        {uuid.New(), uuid.NewString(), domain.ErrNotFound},
	} {
		if err := users.LinkSubject(ctx, tc.id, idp, tc.subject, false); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if got, _ := users.GetByID(ctx, bo.ID); got.Subject != "" || got.PasswordHash != "x" {
		t.Errorf("bo linked: %+v", got)
	}
}

// A session keeps the ID token it was signed in with, when the provider last checked who signed in and whether it
// said admin; a session signed in here has none of them.
func TestSessionOIDC(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", CreatedAt: time.Now()}
	if err := NewUserRepository(db).Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
	sessions := NewSessionRepository(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	authAt := now.Add(-time.Minute)
	if err := sessions.Create(ctx, &domain.Session{TokenHash: uuid.NewString(), UserID: u.ID, ExpiresAt: now.Add(time.Hour), CreatedAt: now,
		IDToken: "eyJ", AuthAt: &authAt, Admin: true, SID: "sid-1"}); err != nil {
		t.Fatal(err)
	}
	local := &domain.Session{TokenHash: uuid.NewString(), UserID: u.ID, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if err := sessions.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	list, err := sessions.ListByUserID(ctx, u.ID, now)
	if err != nil || len(list) != 2 {
		t.Fatalf("sessions = %+v, %v", list, err)
	}
	for _, s := range list {
		got, err := sessions.GetByTokenHash(ctx, s.TokenHash)
		if err != nil {
			t.Fatal(err)
		}
		if s.TokenHash == local.TokenHash {
			if got.IDToken != "" || got.AuthAt != nil || got.Admin || got.SID != "" {
				t.Errorf("local session = %+v", got)
			}
		} else if got.IDToken != "eyJ" || got.AuthAt == nil || !got.AuthAt.Equal(authAt) || !got.Admin || got.SID != "sid-1" {
			t.Errorf("provider session = %+v", got)
		}
	}
}

// Only admins made here count as the instance's admins: the provider's come and go with its groups.
func TestCountLocalAdmins(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	users := NewUserRepository(db)
	before, err := users.CountLocalAdmins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"", uuid.NewString()} {
		u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", IsAdmin: true, CreatedAt: time.Now()}
		if subject != "" {
			u.Issuer, u.Subject = "https://id.example.com", subject
		}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&UserModel{}, "id = ?", u.ID) })
	}
	if n, err := users.CountLocalAdmins(ctx); err != nil || n != before+1 {
		t.Errorf("local admins = %d, %v; want %d", n, err, before+1)
	}
}
