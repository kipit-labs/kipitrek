package http

import (
	"context"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/client"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/delivery/http/middleware"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

type Deps struct {
	// Accounts is the accounts module's service: sign-in, sign-up, sessions, second factors, invites, members.
	Accounts *accounts.Service[domain.User]
	// Profile is kipitrek's part of the account: PATCH /api/me.
	Profile *account.Service
	Hikes   *handler.HikeHandler
	// Social serves the routes shared with the other kipit-labs apps.
	Social  *handler.SocialHandler
	Summits *handler.SummitHandler
	// Notifications tell what others did about someone's hikes and friendships.
	Notifications *handler.NotificationHandler
	// Routes draws planned routes along paths; nil without a router.
	Routes *handler.RouteHandler
	// MCP serves AI agents their tools, once the accounts module let them in.
	MCP http.Handler
	// OIDC is the provider (kipitid) people sign in at; no Issuer for none.
	OIDC client.Config
	// Kipitid is whether the provider is kipitid: its account page then links back here.
	Kipitid bool
	// Theme is the look to take from kipitid, zero for kipitrek's own; nil unless the provider is kipitid.
	Theme func() client.Theme
	// Person is the account here of kipitid's subject, and Planned the hikes, for other kipit apps (world.go). Person is
	// nil unless the provider is kipitid, and an unknown subject accounts.ErrNotFound.
	Person  func(ctx context.Context, subject string) (domain.User, error)
	Planned *hike.Service
	// Poke is kipitid saying its people changed; nil unless the provider is kipitid.
	Poke http.HandlerFunc
	// The account routes left out, as Accounts is set (accountshttp.Options).
	LocalOff, MailOff, PasskeysOff bool
	CookieSecure                   bool
	// Static is the built frontend (index.html at its root). Optional.
	Static fs.FS
	// AppURL is the public base URL, used for canonical links and the sitemap.
	AppURL string
	// HikeMeta finds public hikes to describe in link previews of their pages. Optional.
	HikeMeta HikeMeta
	// RealIPHeader is read for the client IP on requests from TrustedProxies.
	RealIPHeader   string
	TrustedProxies []netip.Prefix
	Log            *slog.Logger
}

// api is /api: the accounts module's routes and kipitrek's, behind the module's session check.
type api struct {
	d       Deps
	log     *slog.Logger
	acc     *accountshttp.Server[domain.User]
	oidc    *client.Client       // nil: no provider
	limiter accountshttp.Limiter // forged sign-in callbacks, per network
	// routes are the patterns served under /api; module those of the accounts module.
	routes, module []string
}

func NewRouter(d Deps) http.Handler {
	_, h := newRouter(d)
	return h
}

func newRouter(d Deps) (*api, http.Handler) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	a := &api{d: d, log: d.Log, limiter: accountshttp.NewLimiter(10, 15*time.Minute)}
	mux := http.NewServeMux()
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, h)
		a.routes = append(a.routes, pattern)
	}
	handle("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if d.OIDC.Issuer != "" {
		a.oidc = client.New(d.OIDC, oidcApp{a})
		handle("GET "+client.StartPath, a.oidc.Start)
		handle("GET "+client.CallbackPath, a.oidcCallback)
	}
	if d.Poke != nil {
		handle("POST "+client.PokePath, d.Poke)
	}
	if a.oidc != nil && d.Person != nil {
		a.mountWorld(handle)
	}
	a.mountAccounts(mux, d)

	own := func(pattern string, h http.HandlerFunc) { handle(pattern, middleware.WithUser(a.user, h).ServeHTTP) }
	own("GET /api/hikes", d.Hikes.List)
	own("POST /api/hikes", d.Hikes.Upload)
	own("GET /api/hikes/tracks", d.Hikes.Tracks)
	own("GET /api/hikes/export", d.Hikes.Export)
	own("POST /api/hikes/export", d.Hikes.ExportSelected)
	own("POST /api/hikes/delete", d.Hikes.DeleteMany)
	own("GET /api/labels", d.Hikes.Labels)
	own("GET /api/tiles", d.Hikes.Tiles)
	own("GET /api/pace", d.Hikes.Pace)
	own("GET /api/summits", d.Summits.Mine)
	own("GET /api/feed", d.Hikes.Feed)
	own("GET /api/notifications", d.Notifications.List)
	own("GET /api/notifications/unread-count", d.Notifications.UnreadCount)
	own("POST /api/notifications/read", d.Notifications.Read)
	if d.Routes != nil {
		own("POST /api/routes/preview", d.Routes.Preview)
	}
	own("PATCH /api/hikes/{id}", d.Hikes.Update)
	own("POST /api/hikes/{id}/done", d.Hikes.MarkDone)
	own("DELETE /api/hikes/{id}", d.Hikes.Delete)
	own("GET /api/hikes/{id}/similar", d.Hikes.Similar)
	own("PUT /api/hikes/{id}/participants/{userId}", d.Hikes.Tag)
	own("DELETE /api/hikes/{id}/participants/{userId}", d.Hikes.Untag)
	// Readable by anyone the owner's visibility allows, signed in or not (optionalRoutes).
	own("GET /api/hikes/{id}", d.Hikes.Get)
	own("GET /api/hikes/{id}/profile", d.Hikes.Profile)
	own("GET /api/hikes/{id}/gpx", d.Hikes.GPX)
	own("GET /api/hikes/{id}/card.png", d.Hikes.Card)
	own("GET /api/hikes/{id}/summits", d.Summits.OnHike)
	own("GET /api/users/{id}", d.Social.User)
	own("GET /api/users/{id}/hikes", d.Hikes.UserList)
	own("GET /api/users/{id}/hikes/tracks", d.Hikes.UserTracks)
	for _, route := range socialRoutes() {
		own(route, d.Social.ServeHTTP)
	}
	handle("/api/", func(w http.ResponseWriter, r *http.Request) {
		handler.WriteError(w, r, accounts.ErrNotFound)
	})

	root := http.NewServeMux()
	protected := a.acc.Protect(mux)
	root.Handle("/api/", protected)
	for _, p := range accountshttp.AgentPaths {
		root.Handle(p, protected)
	}
	root.HandleFunc("GET /robots.txt", robotsHandler(d.AppURL))
	root.HandleFunc("GET /sitemap.xml", sitemapHandler(d.AppURL))
	if d.Static != nil {
		root.Handle("/{$}", withClient(middleware.WithUser(a.user, rootHandler(d.Static, d.AppURL))))
		if d.HikeMeta != nil {
			root.HandleFunc("GET /hikes/{id}", hikePageHandler(d.Static, d.AppURL, d.HikeMeta))
		}
		root.Handle("/", spaHandler(d.Static))
	}
	var h http.Handler = root
	for _, mw := range []func(http.Handler) http.Handler{chimw.Recoverer, requestLogger(os.Stdout), chimw.RequestID} {
		h = mw(h)
	}
	return a, accountshttp.RealIP(accountshttp.Proxies{Header: d.RealIPHeader, Trusted: d.TrustedProxies,
		HeaderSetting: "REAL_IP_HEADER", TrustedSetting: "TRUSTED_PROXIES"}, d.Log)(h)
}

// withClient records the client on the request, as Protect does for /api: a session read outside it keeps its IP.
// RealIP already made RemoteAddr the client's.
func withClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			r = r.WithContext(accounts.WithClient(r.Context(), accounts.Client{UserAgent: r.UserAgent(), IP: ip.String()}))
		}
		next.ServeHTTP(w, r)
	})
}
