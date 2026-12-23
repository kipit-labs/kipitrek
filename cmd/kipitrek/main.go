package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/passkeys"
	"github.com/kipit-labs/kipitid/accounts/security"
	"github.com/kipit-labs/kipitid/accounts/smtp"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"

	"github.com/kipit-labs/kipitrek/internal/config"
	httpdelivery "github.com/kipit-labs/kipitrek/internal/delivery/http"
	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/delivery/mcp"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/brouter"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/gpx"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/ogimage"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/openmeteo"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/overpass"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
	"github.com/kipit-labs/kipitrek/internal/usecase/summit"
	"github.com/kipit-labs/kipitrek/internal/usecase/weather"
	"github.com/kipit-labs/kipitrek/web"
	"gorm.io/gorm"
)

func main() {
	run := run
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "import-peaks":
			run = func() error { return importPeaks(os.Args[2:]) }
		case "leave-kipitid":
			run = func() error { return leaveCmd(os.Args[2:]) }
		}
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
	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}

	if cfg.OIDCIssuer == "" {
		if err := stillOnKipitid(ctx, db); err != nil {
			return err
		}
	}

	// Without SMTP, sign-ups aren't verified and admins hand out the links.
	var mailer accounts.Mailer
	if cfg.SMTP != nil {
		// shortcut: with no STARTTLS on offer, emails go in clear text as they always did (never the password, except to
		// localhost); refuse it behind a setting if a relay across the internet needs it.
		m, err := smtp.New(smtp.Config{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username,
			Password: cfg.SMTP.Password, From: cfg.SMTP.From, Security: smtp.Auto, Insecure: true})
		if err != nil {
			return err
		}
		mailer = m
	} else {
		slog.Info("SMTP not configured: sign-ups aren't verified and no email is sent")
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
			// A sync, then the links kipitid didn't take yet: they need kipitid's people here first.
			if err := a.puller.Sync(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("kipitid's first sync", "err", err)
			}
			if err := a.accounts.FinishLinks(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("kipitid didn't take what accounts owe it: pushed at their next sign-in or start", "err", err)
			}
			a.puller.Run(ctx, func(err error) { slog.Warn("kipitid sync", "err", err) })
		}()
	}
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
	err = srv.Shutdown(shutdownCtx)
	a.accounts.Wait() // the emails on their way
	return err
}

// app is the wired application: the HTTP API and the services background
// jobs run on.
type app struct {
	router   http.Handler
	accounts *accounts.Service[domain.User]
	hikes    *hike.Service
	weather  *weather.Service // nil when WEATHER_URL is empty
	// puller keeps the copy of kipitid's people and friendships, people; nil unless the provider is kipitid.
	puller *kipitid.Puller
	people *postgres.People
}

// providerHTTP reaches the sign-in provider; nil is the client module's default. Tests make it fail.
var providerHTTP *http.Client

// accountOptions are the accounts module's options any use of it here needs, the leave command's too.
func accountOptions(cfg *config.Config, log *slog.Logger) accounts.Options[domain.User] {
	return accounts.Options[domain.User]{Account: func(u *domain.User) *accounts.Account { return &u.Account },
		Hasher: security.NewBcryptHasher(0), Log: log, NewID: uuid.NewString, Name: "kipitrek", AppURL: cfg.AppURL,
		AuditRetention: cfg.AuditRetention}
}

func homeProvider(issuer string) *accounts.Provider {
	return &accounts.Provider{Name: hostOf(issuer), Issuer: issuer}
}

// wire builds the application on db. mailer may be nil (no SMTP). With kipitid as the provider, people, friendships
// and profiles are kipitid's, and the app keeps a copy (a.puller).
func wire(ctx context.Context, cfg *config.Config, db *gorm.DB, mailer accounts.Mailer) (*app, error) {
	log := slog.Default()
	opts := accountOptions(cfg, log)
	opts.Mailer, opts.Registration, opts.LocalOff = mailer, cfg.RegistrationEnabled, cfg.LocalLoginOff
	opts.KeyName, opts.SetupToken, opts.SetupTokenName = "SECRET_KEY", cfg.SetupToken, "SETUP_TOKEN"
	opts.AdminMFAOptional = cfg.AdminMFAOptional
	opts.AgentScopes, opts.AgentDocument = mcp.Scopes, accountshttp.AgentDocument(cfg.AppURL)
	if v, err := passkeys.New(cfg.AppURL, "kipitrek"); err != nil {
		log.Info("passkeys off", "err", err)
	} else {
		opts.Passkeys = v
	}
	if cfg.SecretKey == "" {
		log.Info("authenticator apps off: no SECRET_KEY to seal their keys with; passkeys still serve as a second factor")
	} else {
		secrets, err := security.NewSecrets(cfg.SecretKey)
		if err != nil {
			return nil, err
		}
		opts.Secrets, opts.DeviceKey = secrets, security.DeviceKey(cfg.SecretKey, "kipitrek")
	}
	noSecondFactor(opts, log)

	accountsRepo := postgres.NewAccounts(db)
	friendships := postgres.NewFriendshipRepository(db)
	socialSvc := social.NewService(friendships, time.Now)
	var friends socialhttp.Service = socialSvc
	var picture handler.Picture
	hikeSvc := hike.NewService(postgres.NewHikeRepository(db), gpx.NewParser(), socialSvc)
	interactions := social.NewInteractions(socialSvc, postgres.NewInteractionRepository(db))
	summitSvc := summit.NewService(postgres.NewPeakRepository(db), overpass.NewClient(overpass.DefaultURL), hikeSvc)

	a := &app{hikes: hikeSvc}
	var poke http.HandlerFunc
	oidc := kipitid.Config{Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret,
		AppURL: cfg.AppURL, SecureCookies: cfg.CookieSecure, HTTPClient: providerHTTP}
	if cfg.OIDCIssuer != "" {
		opts.Home = homeProvider(cfg.OIDCIssuer)
		log.Info("OpenID Connect sign-in on", "issuer", cfg.OIDCIssuer, "local_login", !cfg.LocalLoginOff)
		if w := registrationWarning(cfg); w != "" {
			log.Warn(w)
		}
		// The sync's own client: the API's signs people in.
		c := kipitid.New(oidc, nil)
		connected, err := waitForIssuer(ctx, c.IsKipitid)
		if err != nil {
			return nil, err
		}
		people := postgres.NewPeople(db, cfg.OIDCIssuer)
		if !connected {
			if err := neverKipitid(ctx, people, cfg.OIDCIssuer); err != nil {
				return nil, err
			}
		} else {
			a.puller = c.Puller(people, postgres.SyncedFriendships{FriendshipRepository: friendships})
			a.people = people
			friends, poke = kipitidFriends{a.puller.Friends(socialSvc), socialSvc, people}, a.puller.Poke
			picture = a.puller.Picture
			opts.Kipitid = kipitidWorld{a.puller, accountsRepo}
			log.Info("connected to kipitid: people, friends and profiles are its")
		}
	}
	opts.Agents = accountsRepo
	repo := accountsRepo
	if a.puller != nil {
		repo = accountsRepo.Connected()
	}
	a.accounts = accounts.New[domain.User](repo, opts)
	if err := a.accounts.InitAuth(ctx); err != nil {
		return nil, err
	}
	profiles := account.NewService(accountsRepo, a.puller != nil)
	if cfg.WeatherURL != "" {
		a.weather = weather.NewService(postgres.NewWeatherRepository(db), gpx.NewParser(), openmeteo.NewClient(cfg.WeatherURL))
	}

	var routes *handler.RouteHandler
	if cfg.RouterURL != "" {
		routes = handler.NewRouteHandler(hike.NewPlanner(brouter.NewClient(cfg.RouterURL, cfg.RouterProfile)))
		log.Info("route planner on", "router", hostOf(cfg.RouterURL))
	}
	a.router = httpdelivery.NewRouter(httpdelivery.Deps{
		Accounts:       a.accounts,
		Profile:        profiles,
		Hikes:          handler.NewHikeHandler(hikeSvc, interactions, ogimage.Render, cfg.MaxUploadMB<<20),
		Social:         handler.NewSocialHandler(friends, picture, interactions, hikeSvc.Item, profiles),
		Summits:        handler.NewSummitHandler(summitSvc),
		Notifications:  handler.NewNotificationHandler(postgres.NewNotificationRepository(db, a.puller == nil)),
		Routes:         routes,
		MCP:            mcp.Handler(mcp.Services{Hikes: hikeSvc, Summits: summitSvc}, log),
		OIDC:           oidc,
		Kipitid:        a.puller != nil,
		Poke:           poke,
		LocalOff:       cfg.LocalLoginOff,
		MailOff:        mailer == nil,
		PasskeysOff:    opts.Passkeys == nil,
		CookieSecure:   cfg.CookieSecure,
		Static:         web.Dist(),
		AppURL:         cfg.AppURL,
		HikeMeta:       hikeSvc,
		RealIPHeader:   cfg.RealIPHeader,
		TrustedProxies: cfg.TrustedProxies,
		Log:            log,
	})
	return a, nil
}

// noSecondFactor logs, as an error, a server where admins can't open the admin pages: they need a second factor, and
// none can be set up here. kipitrek starts all the same: members aren't held back. With local login off, admins are
// the provider's, and its second factor counts. With ADMIN_MFA=false they need none.
func noSecondFactor(opts accounts.Options[domain.User], log *slog.Logger) {
	if opts.Secrets == nil && opts.Passkeys == nil && !opts.LocalOff && !opts.AdminMFAOptional {
		log.Error("admins can't open the admin pages: they need a second factor and none can be set up. Set SECRET_KEY " +
			"(authenticator apps), or APP_URL at a host name over HTTPS (passkeys)")
	}
}

// hostOf is the provider's host, as the sign-in pages name it.
func hostOf(issuer string) string {
	if u, err := url.Parse(issuer); err == nil && u.Host != "" {
		return u.Host
	}
	return issuer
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
