package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open connects to Postgres, retrying while the database starts up.
func Open(ctx context.Context, dsn string) (*gorm.DB, error) {
	cfg := &gorm.Config{
		TranslateError: true,
		Logger:         logger.Default.LogMode(logger.Warn),
	}
	d, err := dialector(dsn)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 1; attempt <= 10; attempt++ {
		db, err := gorm.Open(d, cfg)
		if err == nil {
			sqlDB, err := db.DB()
			if err == nil {
				if err = sqlDB.PingContext(ctx); err == nil {
					return db, nil
				}
			}
			lastErr = err
		} else {
			lastErr = err
		}
		slog.Warn("database not ready, retrying", "attempt", attempt, "err", lastErr)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, fmt.Errorf("connect to database: %w", lastErr)
}

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate enables PostGIS, runs the goose migrations of the account tables (the accounts module's schema), then
// auto-migrates kipitrek's own models.
func Migrate(ctx context.Context, db *gorm.DB) error {
	if err := db.Exec("CREATE EXTENSION IF NOT EXISTS postgis").Error; err != nil {
		return fmt.Errorf("enable postgis: %w", err)
	}
	if err := migrateAccounts(ctx, db, -1); err != nil {
		return err
	}
	if err := db.AutoMigrate(&UserModel{}, &HikeModel{}, &FriendshipModel{}, &HikeParticipantModel{}, &HikeLabelModel{}, &HikeBestEffortModel{}, &HikeTileModel{}, &PeakModel{}, &HikeKudosModel{}, &HikeCommentModel{}, &KipitidCursorModel{}); err != nil {
		return err
	}
	if err := migrateNotifications(db); err != nil {
		return err
	}
	// One friendship per pair, whichever side sent the request.
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_friendships_pair
		ON friendships (LEAST(requester_id, addressee_id), GREATEST(requester_id, addressee_id))`).Error; err != nil {
		return err
	}
	// Leftovers from uploaded profile pictures, replaced by generated blobatars.
	if err := db.Exec("DROP TABLE IF EXISTS user_avatars").Error; err != nil {
		return err
	}
	return db.Exec("ALTER TABLE users DROP COLUMN IF EXISTS avatar_updated_at").Error
}

// migrateAccounts runs the account migrations up to version, all of them for -1, or down to it when the database is
// further.
func migrateAccounts(ctx context.Context, db *gorm.DB, version int64) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	fsys, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
	if err != nil {
		return err
	}
	if version < 0 {
		_, err = p.Up(ctx)
	} else if cur, cerr := p.GetDBVersion(ctx); cerr != nil {
		err = cerr
	} else if cur > version {
		_, err = p.DownTo(ctx, version)
	} else {
		_, err = p.UpTo(ctx, version)
	}
	if err != nil {
		return fmt.Errorf("migrate accounts: %w", err)
	}
	return nil
}
