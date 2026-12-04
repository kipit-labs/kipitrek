//go:build integration

package postgres

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// tempDB is a new, empty database on TEST_DATABASE_URL's server, dropped after the test: for the tests that need a
// store of their own (the accounts contract empties it) or a schema of their own (the migration test).
func tempDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	server, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "kipitrek_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := server.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		if err := server.Exec("DROP DATABASE " + name + " WITH (FORCE)").Error; err != nil {
			t.Error(err)
		}
		if sqlDB, err := server.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}
