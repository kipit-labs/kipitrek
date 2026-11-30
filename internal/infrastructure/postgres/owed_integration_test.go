//go:build integration

package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// The link step owes kipitid the account's friendships, in the link itself.
func TestUserLinkOwes(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	u := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "h", CreatedAt: time.Now()}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", u.ID) })
	if err := users.LinkSubject(ctx, u.ID, issuer, uuid.NewString(), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); !got.ImportOwed {
		t.Errorf("linked: %+v", got)
	}
	if err := users.Settled(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, u.ID); got.ImportOwed {
		t.Errorf("settled: %+v", got)
	}
}
