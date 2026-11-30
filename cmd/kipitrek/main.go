package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"

	"github.com/kipit-labs/kipitrek/internal/config"
	httpdelivery "github.com/kipit-labs/kipitrek/internal/delivery/http"
	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/gpx"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/ogimage"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/openmeteo"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/overpass"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/security"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/smtp"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
	"github.com/kipit-labs/kipitrek/internal/usecase/admin"
	"github.com/kipit-labs/kipitrek/internal/usecase/auth"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
	"github.com/kipit-labs/kipitrek/internal/usecase/summit"
	"github.com/kipit-labs/kipitrek/internal/usecase/weather"
	"github.com/kipit-labs/kipitrek/web"
	"gorm.io/gorm"
)

func main() {
	run := run
	if len(os.Args) > 1 && os.Args[1] == "import-peaks" {
		run = func() error { return importPeaks(os.Args[2:]) }
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	if err := migrate(db, cfg); err != nil {
		return err
	}

	// Without SMTP, accounts sign in unverified and admins hand out links.
	var mailer domain.Mailer
	if cfg.SMTP != nil {
		m, err := smtp.NewMailer(smtp.Config(*cfg.SMTP))
		if err != nil {
			return err
		}
		mailer = m
	} else {
		slog.Info("SMTP not configured: emails are not verified and no email is sent")
	}

	a, err := wire(ctx, cfg, db, mailer)
	if err != nil {
		return err
	}
	if a.puller != nil {
		// Before anything pulls: the first snapshot replaces the profiles of the accounts signed in before it.
		if err := a.people.OweProfiles(ctx); err != nil {
			return err
		}
		go func() {
			if err := a.auth.SettleOwed(ctx); err != nil {
				slog.Warn("kipitid didn't take what accounts owe it: pushed at their next sign-in or start", "err", err)
			}
			a.puller.Run(ctx, func(err error) { slog.Warn("kipitid sync", "err", err) })
		}()
	}
	go purgeExpired(ctx, a.auth)
	go refreshDerived(ctx, a.hikes)
	if a.weather != nil {
		go fetchWeather(ctx, a.weather)
	} else {
		slog.Info("WEATHER_URL is empty: hikes get no weather")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           a.router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// app is the wired application: the HTTP API and the services background
// jobs run on.
type app struct {
	router  http.Handler
	auth    *auth.Service
	hikes   *hike.Service
	weather *weather.Service // nil when WEATHER_URL is empty
	// puller keeps the copy of kipitid's people and friendships, people; nil unless the provider is kipitid.
	puller *kipitid.Puller
	people *postgres.People
}

// providerHTTP reaches the sign-in provider; nil is the client module's default. Tests make it fail.
var providerHTTP *http.Client

// wire builds the application on db. mailer may be nil (no SMTP). With kipitid as the provider, people, friendships
// and profiles are kipitid's, and the app keeps a copy (a.puller).
func wire(ctx context.Context, cfg *config.Config, db *gorm.DB, mailer domain.Mailer) (*app, error) {
	users := postgres.NewUserRepository(db)
	sessions := postgres.NewSessionRepository(db)
	authSvc, err := auth.NewService(
		users,
		sessions,
		postgres.NewEmailVerificationRepository(db),
		postgres.NewPasswordResetRepository(db),
		security.NewBcryptHasher(0),
		mailer,
		cfg.SessionTTL,
		cfg.AppURL,
		cfg.RegistrationEnabled,
		auth.OIDC{Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, LocalOff: cfg.LocalLoginOff},
	)
	if err != nil {
		return nil, err
	}
	authH := handler.NewAuthHandler(authSvc, cfg.CookieSecure)
	var oidcH *handler.OIDCHandler
	if cfg.OIDCIssuer != "" {
		oidcH = handler.NewOIDCHandler(authSvc, authH, kipitid.Config{Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret, AppURL: cfg.AppURL, SecureCookies: cfg.CookieSecure, HTTPClient: providerHTTP})
		slog.Info("OpenID Connect sign-in on", "issuer", cfg.OIDCIssuer, "local_login", !cfg.LocalLoginOff)
	}
	adminSvc := admin.NewService(users, sessions, authSvc)
	accountSvc := account.NewService(users)
	friendships := postgres.NewFriendshipRepository(db)
	socialSvc := social.NewService(friendships, time.Now)
	var friends socialhttp.Service = socialSvc
	hikeSvc := hike.NewService(postgres.NewHikeRepository(db), gpx.NewParser(), socialSvc)
	interactions := social.NewInteractions(socialSvc, postgres.NewInteractionRepository(db))
	summitSvc := summit.NewService(postgres.NewPeakRepository(db), overpass.NewClient(overpass.DefaultURL), hikeSvc)

	a := &app{auth: authSvc, hikes: hikeSvc}
	var poke http.HandlerFunc
	if oidcH != nil {
		connected, err := isKipitid(ctx, oidcH.Client())
		if err != nil {
			return nil, err
		}
		people := postgres.NewPeople(db, cfg.OIDCIssuer)
		if !connected {
			if err := neverKipitid(ctx, people, cfg.OIDCIssuer); err != nil {
				return nil, err
			}
		} else {
			a.puller = oidcH.Client().Puller(people, friendships)
			a.people = people
			friends, poke = kipitidFriends{a.puller.Friends(socialSvc), socialSvc, people}, a.puller.Poke
			authSvc.ConnectKipitid(linker{a.puller})
			accountSvc.ConnectKipitid()
			slog.Info("connected to kipitid: people, friends and profiles are its")
		}
	}
	if cfg.WeatherURL != "" {
		a.weather = weather.NewService(postgres.NewWeatherRepository(db), gpx.NewParser(), openmeteo.NewClient(cfg.WeatherURL))
	}

	a.router = httpdelivery.NewRouter(httpdelivery.Deps{
		Auth:           authH,
		OIDC:           oidcH,
		Account:        handler.NewAccountHandler(accountSvc),
		Hikes:          handler.NewHikeHandler(hikeSvc, interactions, ogimage.Render, cfg.MaxUploadMB<<20),
		Social:         handler.NewSocialHandler(friends, interactions, hikeSvc.Item, accountSvc),
		Poke:           poke,
		Summits:        handler.NewSummitHandler(summitSvc),
		Admin:          handler.NewAdminHandler(adminSvc, authSvc),
		Authenticator:  authSvc,
		Static:         web.Dist(),
		AppURL:         cfg.AppURL,
		HikeMeta:       hikeSvc,
		RealIPHeader:   cfg.RealIPHeader,
		TrustedProxies: cfg.TrustedProxies,
	})
	return a, nil
}

// refreshDerived backfills statistics of hikes imported by an older version.
func refreshDerived(ctx context.Context, svc *hike.Service) {
	n, err := svc.RefreshDerived(ctx)
	if err != nil && ctx.Err() == nil {
		slog.Warn("refresh derived hike stats", "err", err)
	}
	if n > 0 {
		slog.Info("refreshed derived hike stats", "hikes", n)
	}
}

// fetchWeather fills in the weather of finished hikes, a batch at a time.
func fetchWeather(ctx context.Context, svc *weather.Service) {
	for {
		n, err := svc.Fetch(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("fetch hike weather", "err", err)
		}
		if n > 0 {
			slog.Info("fetched hike weather", "hikes", n)
		}
		// A full batch means more are waiting, e.g. while backfilling.
		wait := 10 * time.Minute
		if err == nil && n == weather.BatchSize {
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func purgeExpired(ctx context.Context, svc *auth.Service) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := svc.PurgeExpired(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("purge expired sessions and verifications", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// migrate brings the schema up to date; without a sign-in provider, the oldest account administers an instance left
// with no admin. With one, its groups name the admins: a member made here is never promoted behind them.
func migrate(db *gorm.DB, cfg *config.Config) error {
	if err := postgres.Migrate(db); err != nil {
		return err
	}
	if cfg.OIDCIssuer != "" {
		return nil
	}
	return postgres.PromoteOldest(db)
}
