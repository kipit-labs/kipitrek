//go:build integration

package main

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// With no admin left, a restart makes the oldest account admin, unless a provider is set: its groups name the admins,
// and a member made here is never promoted behind them. Run in a transaction rolled back after.
func TestMigrateAdmin(t *testing.T) {
	db := newTestApp(t).db
	for _, tc := range []struct {
		issuer string
		want   int64
	}{{"", 1}, {"https://id.example.com", 0}} {
		rollback := errors.New("rollback")
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("UPDATE users SET is_admin = false").Error; err != nil {
				return err
			}
			if err := migrate(tx, &config.Config{OIDCIssuer: tc.issuer}); err != nil {
				return err
			}
			var n int64
			if err := tx.Model(&postgres.UserModel{}).Where("is_admin").Count(&n).Error; err != nil {
				return err
			}
			if n != tc.want {
				t.Errorf("issuer %q: %d admins, want %d", tc.issuer, n, tc.want)
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
	}
}
