package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social/socialhttp"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

type access int

const (
	public access = iota // anyone, signed in or not
	user                 // signed in
	admin                // signed in as an admin past their second factor
	agent                // an AI agent's token alone: a session is no way in
	pass                 // another kipit app's server, with a pass kipitid signed for someone: a session is no way in
)

// routeAccess is the security contract of kipitrek's own routes: each declares who may call it. A new route fails
// TestEveryRouteDeclaresItsAccess until it is listed here. The accounts module's routes declare theirs
// (accountshttp.Public, and /api/admin for admins): moduleAccess.
var routeAccess = map[string]access{
	"GET /api/health":             public,
	"GET /api/auth/oidc/start":    public,
	"GET /api/auth/oidc/callback": public, // the browser's sign-in cookie and the provider's code are the credential
	"POST /api/kipitid/poke":      public, // kipitid saying "pull": it carries nothing, and pulls once a second at most

	"GET /api/world/v1/app":        public,
	"GET /api/world/v1/hikes":      pass,
	"GET /api/world/v1/hikes/{id}": pass,
	"GET /api/world/v1/walks":      pass,
	"GET /api/world/v1/walks/{id}": pass,

	"GET /api/hikes/{id}":              public,
	"GET /api/hikes/{id}/profile":      public,
	"GET /api/hikes/{id}/gpx":          public,
	"GET /api/hikes/{id}/card.png":     public,
	"GET /api/hikes/{id}/summits":      public,
	"GET /api/hikes/{id}/comments":     public,
	"GET /api/social/people/{id}":      public,
	"GET /api/users/{id}":              public,
	"GET /api/users/{id}/hikes":        public,
	"GET /api/users/{id}/hikes/tracks": public,

	"GET /api/hikes":                               user,
	"POST /api/hikes":                              user,
	"GET /api/hikes/tracks":                        user,
	"GET /api/hikes/export":                        user,
	"POST /api/hikes/export":                       user,
	"POST /api/hikes/delete":                       user,
	"GET /api/labels":                              user,
	"GET /api/tiles":                               user,
	"GET /api/pace":                                user,
	"GET /api/summits":                             user,
	"GET /api/feed":                                user,
	"GET /api/notifications":                       user,
	"GET /api/notifications/unread-count":          user,
	"POST /api/notifications/read":                 user,
	"POST /api/routes/preview":                     user,
	"PATCH /api/hikes/{id}":                        user,
	"POST /api/hikes/{id}/done":                    user,
	"DELETE /api/hikes/{id}":                       user,
	"GET /api/hikes/{id}/similar":                  user,
	"PUT /api/hikes/{id}/kudos":                    user,
	"DELETE /api/hikes/{id}/kudos":                 user,
	"POST /api/hikes/{id}/comments":                user,
	"DELETE /api/hikes/{id}/comments/{commentId}":  user,
	"PUT /api/hikes/{id}/participants/{userId}":    user,
	"DELETE /api/hikes/{id}/participants/{userId}": user,
	"GET /api/social/connections":                  user,
	"PUT /api/social/friends/{id}":                 user,
	"DELETE /api/social/friends/{id}":              user,
	"GET /api/social/people/{id}/picture":          user,
	"GET /api/social/blocks":                       user,
	"PUT /api/social/blocks/{id}":                  user,
	"DELETE /api/social/blocks/{id}":               user,
	"/api/":                                        user, // no such route: signed out, it doesn't say so

	// The accounts module's (moduleAccess declares the rest), pinned: an admin ends a member's sessions or deletes them.
	"DELETE /api/admin/users/{id}":                admin,
	"GET /api/admin/users/{id}/sessions":          admin,
	"DELETE /api/admin/users/{id}/sessions":       admin,
	"DELETE /api/admin/users/{id}/sessions/{sid}": admin,
}

// moduleAccess is who may call a route of the accounts module, as it declares it.
func moduleAccess(route string) access {
	switch {
	case route == accounts.MCPPath:
		return agent
	case accountshttp.Public(route):
		return public
	case strings.Contains(route, " /api/admin/"):
		return admin
	}
	return user
}

func accountOf(u *domain.User) *accounts.Account { return &u.Account }

// fakeAccounts is the accounts module over its fake store, with a session for each token: the user's groups.
func fakeAccounts(t *testing.T, home *accounts.Provider, sessions map[string][]string) *accounts.Service[domain.User] {
	t.Helper()
	ctx := context.Background()
	store := accountstest.NewFake[domain.User](accountOf, time.Now)
	for token, groups := range sessions {
		var u domain.User
		u.Email, u.Groups = token+"@example.com", groups
		u, err := store.CreateUser(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		if err := store.CreateSession(ctx, accounts.Session{ID: uuid.NewString(), TokenHash: accounts.HashToken(token),
			UserID: u.ID, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(time.Hour), AMR: []string{"pwd"}}); err != nil {
			t.Fatal(err)
		}
	}
	return accounts.New[domain.User](store, accounts.Options[domain.User]{Account: accountOf, Hasher: accountstest.Hasher{},
		Mailer: &accountstest.Mailer{}, Name: "kipitrek", Secrets: accountstest.Secrets{}, Passkeys: &accountstest.WebAuthn{},
		Home: home, Agents: store, AgentScopes: []string{"read"}, AgentDocument: func(context.Context, string) ([]byte, error) { return nil, accounts.ErrNotFound }})
}

// fullRouter serves every route, the provider's included: "user" is a plain user's session, "admin" an admin's with
// no second factor. kipitrek's handlers have no services behind them.
func fullRouter(t *testing.T) (*api, http.Handler) {
	t.Helper()
	issuer := "http://127.0.0.1:1"
	svc := fakeAccounts(t, &accounts.Provider{Name: "id", Issuer: issuer}, map[string][]string{"user": nil, "admin": {accounts.GroupAdmin}})
	return newRouter(Deps{Accounts: svc, Routes: handler.NewRouteHandler(nil), Person: func(context.Context, string) (domain.User, error) { return domain.User{}, accounts.ErrNotFound }, Poke: func(http.ResponseWriter, *http.Request) {}, MCP: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		OIDC: client.Config{Issuer: issuer, ClientID: "kipitrek", ClientSecret: "s", AppURL: "http://localhost"}})
}

func accessOf(t *testing.T, a *api, route string) (access, bool) {
	t.Helper()
	if acc, ok := routeAccess[route]; ok {
		return acc, true
	}
	if slices.Contains(a.module, route) {
		return moduleAccess(route), true
	}
	return 0, false
}

func TestEveryRouteDeclaresItsAccess(t *testing.T) {
	a, _ := fullRouter(t)
	seen := map[string]bool{}
	for _, r := range a.routes {
		seen[r] = true
		if _, ok := accessOf(t, a, r); !ok {
			t.Errorf("%s is not in routeAccess: declare who may call it", r)
		}
	}
	for r := range routeAccess {
		if !seen[r] {
			t.Errorf("routeAccess lists %s, which the router no longer serves", r)
		}
	}
}

// Every route the shared social module serves is mounted, behind the session check.
func TestSharedSocialRoutesAreMounted(t *testing.T) {
	a, _ := fullRouter(t)
	seen := map[string]bool{}
	for _, r := range a.routes {
		seen[r] = true
	}
	for _, r := range append(socialhttp.Routes, socialhttp.ItemRoutes(handler.HikeItemPattern)...) {
		if !seen[r] {
			t.Errorf("%s is not mounted", r)
		}
	}
}

// kipitrek's handlers are nil: a request that got past the session check would panic into a 500, so only the check
// can answer these.
func TestRoutesRejectWhoMayNotCallThem(t *testing.T) {
	a, h := fullRouter(t)
	for _, r := range a.routes {
		method, pattern, ok := strings.Cut(r, " ")
		switch {
		case r == accounts.MCPPath: // any method
			method, pattern = http.MethodPost, r
		case !ok:
			method, pattern = http.MethodGet, r+"nothing-here"
		}
		path := strings.NewReplacer("{id}", uuid.NewString(), "{commentId}", uuid.NewString(), "{userId}", uuid.NewString(),
			"{group}", "admin", "{sid}", uuid.NewString()).Replace(pattern)

		call := func(session string) int {
			req := httptest.NewRequest(method, path, nil)
			if session != "" {
				req.AddCookie(&http.Cookie{Name: "kipitrek_session", Value: session})
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec.Code
		}
		acc, _ := accessOf(t, a, r)
		switch acc {
		case user, agent, pass:
			for _, s := range []string{"", "expired"} {
				if got := call(s); got != http.StatusUnauthorized {
					t.Errorf("%s with session %q: %d, want 401", r, s, got)
				}
			}
			if got := call("user"); acc != user && got != http.StatusUnauthorized {
				t.Errorf("%s with a person's session: %d, want 401", r, got)
			}
		case admin:
			if got := call(""); got != http.StatusUnauthorized {
				t.Errorf("%s signed out: %d, want 401", r, got)
			}
			for _, s := range []string{"user", "admin"} { // an admin needs their second factor too
				if got := call(s); got != http.StatusForbidden {
					t.Errorf("%s as %s: %d, want 403", r, s, got)
				}
			}
		}
	}
}

func TestCrossSiteWritesAreRejected(t *testing.T) {
	_, h := fullRouter(t)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req := httptest.NewRequest(method, "/api/auth/login", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("cross-site %s: %d, want 403", method, rec.Code)
		}
	}
}

// Without a provider its routes don't exist.
func TestOIDCRoutesNeedAProvider(t *testing.T) {
	a, _ := newRouter(Deps{Accounts: fakeAccounts(t, nil, nil)})
	for _, r := range a.routes {
		if strings.Contains(r, "/auth/oidc/") {
			t.Errorf("%s is served without a provider", r)
		}
	}
}

// The provider's callback counts against the browser's network like a sign-in, and over the limit lands on the
// sign-in page: forged callbacks can't make the app redeem bogus codes until the provider stops answering it.
func TestOIDCCallbackLimited(t *testing.T) {
	_, h := fullRouter(t)
	last := 0
	var loc string
	for range 11 {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?state=forged&code=bogus", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		last, loc = rec.Code, rec.Header().Get("Location")
	}
	if last != http.StatusFound || loc != "/login?external_error="+accountshttp.CodeTooManyAttempts {
		t.Errorf("11th callback: %d %s", last, loc)
	}
}
