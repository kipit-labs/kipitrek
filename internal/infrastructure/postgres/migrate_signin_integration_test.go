//go:build integration

package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/security"
)

// A 1.8.0 password signs in through the module once migrated, and a 1.8.0 reset link (its token's SHA-256, in hex)
// sets a new one.
func TestMigratedCredentialsWork(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	if err := db.Exec(schema180).Error; err != nil {
		t.Fatal(err)
	}
	hasher := security.NewBcryptHasher(4)
	hash, err := hasher.Hash("old password 1")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("old-reset-token"))
	for _, q := range []string{
		`INSERT INTO users (id, email, name, password_hash, email_verified_at, created_at)
			VALUES ('` + oldAdmin + `', 'ana@example.com', 'Ana', '` + hash + `', now(), now())`,
		`INSERT INTO users (id, email, name, password_hash, created_at)
			VALUES ('` + oldBanned + `', 'bo@example.com', 'Bo', '` + hash + `', now())`,
		`INSERT INTO password_resets (user_id, token_hash, expires_at, created_at)
			VALUES ('` + oldBanned + `', '` + hex.EncodeToString(sum[:]) + `', now() + interval '1 hour', now())`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	svc := accounts.New[domain.User](NewAccounts(db), accounts.Options[domain.User]{
		Account: func(u *domain.User) *accounts.Account { return &u.Account }, Hasher: hasher,
		Mailer: &accountstest.Mailer{}, Name: "kipitrek", NewID: uuid.NewString})

	ctx = accounts.WithClient(ctx, accounts.Client{IP: "192.0.2.1"})
	if u, _, err := svc.Login(ctx, "ana@example.com", "old password 1", ""); err != nil || u.ID != oldAdmin {
		t.Errorf("sign-in with the 1.8.0 password: %+v, %v", u, err)
	}
	if u, _, err := svc.ResetPassword(ctx, "old-reset-token", "new password 22", ""); err != nil || u.ID != oldBanned {
		t.Fatalf("the 1.8.0 reset link: %+v, %v", u, err)
	}
	if _, _, err := svc.Login(ctx, "bo@example.com", "new password 22", ""); err != nil {
		t.Errorf("sign-in with the password the link set: %v", err)
	}
	if _, _, err := svc.Login(ctx, "bo@example.com", "old password 1", ""); err == nil {
		t.Error("the password before the reset still signs in")
	}
}
