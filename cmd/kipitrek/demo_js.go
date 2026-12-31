package main

import (
	"context"
	"log/slog"
	"os"
	"syscall/js"

	"github.com/kipit-labs/kipitidy/demo"
	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/overpass"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/usecase/summit"
)

// The website's demo: this server built for the browser (make demo), its database in the tab's memory. It answers the
// requests web/src/demo hands it instead of listening. What it asks of other servers, the page answers (services.ts).

func init() { serveDemo = runDemo }

// runDemo hands the page weather() too: a promise of the hikes' weather being in. The page's own address and settings are
// in the environment.
func runDemo() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	os.Stdout = nil // the log of requests
	ctx := context.Background()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}
	app, err := wire(ctx, cfg, db, nil)
	if err != nil {
		return err
	}
	peaks := summit.NewService(postgres.NewPeakRepository(db), overpass.NewClient(overpass.DefaultURL), nil)
	if _, err := peaks.Import(ctx, domain.Bounds{MinLon: -180, MinLat: -90, MaxLon: 180, MaxLat: 90}); err != nil {
		return err
	}
	app.weather.Pause = 0
	weather := demo.Promise(func([]js.Value) (any, error) {
		for {
			if n, err := app.weather.Fetch(ctx); n == 0 || err != nil {
				return nil, err
			}
		}
	})
	demo.Serve(ctx, app.router, weather)
	return nil
}
