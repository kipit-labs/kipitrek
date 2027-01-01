package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social/socialhttp"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/handler"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/account"
)

// publicRoutes are kipitrek's own routes reachable without a session, beside the accounts module's.
var publicRoutes = append([]string{
	"GET /api/health",
	// kipitid's poke says only "pull": anyone may send one (client.PokePath).
	"POST " + client.PokePath,
	"GET " + client.StartPath,
	"GET " + client.CallbackPath, // the browser's sign-in cookie and the provider's code are the credential
}, worldRoutes...) // another app's server calls these, with a pass

// optionalRoutes read the session when there is one: signed out, they show what anyone may see (a public hike, a
// profile).
var optionalRoutes = func() []string {
	m := []string{
		"GET /api/hikes/{id}", "GET /api/hikes/{id}/profile", "GET /api/hikes/{id}/gpx", "GET /api/hikes/{id}/card.png",
		"GET /api/hikes/{id}/summits", "GET /api/users/{id}", "GET /api/users/{id}/hikes", "GET /api/users/{id}/hikes/tracks",
	}
	for _, route := range socialRoutes() {
		if socialhttp.Public(route) {
			m = append(m, route)
		}
	}
	return m
}()

// socialRoutes are the routes shared with the other kipit-labs apps: friends, profiles, kudos and comments on hikes.
func socialRoutes() []string {
	return append(slices.Clone(socialhttp.Routes), socialhttp.ItemRoutes(handler.HikeItemPattern)...)
}

// mountAccounts serves the accounts module's routes (sign-in, sign-up, account, sessions, passkeys, second factors,
// invites, members, audit) on mux.
func (a *api) mountAccounts(mux *http.ServeMux, d Deps) {
	o := accountshttp.Options[domain.User]{Cookie: "kipitrek", Secure: d.CookieSecure, Log: d.Log,
		WriteError: handler.WriteError,
		State:      a.state,
		UpdateMe: func(ctx context.Context, me domain.User, decode func(any) error) (domain.User, error) {
			var p account.Profile
			if err := decode(&p); err != nil {
				return domain.User{}, err
			}
			return d.Profile.UpdateMe(ctx, me, p)
		},
		Public: append(slices.Clone(publicRoutes), optionalRoutes...), LocalOff: d.LocalOff, MailOff: d.MailOff,
		PasskeysOff: d.PasskeysOff, ProvidersOff: true, Agents: d.MCP}
	if a.oidc != nil {
		o.Home = home{a}
	}
	a.acc = accountshttp.Mount(mux, d.Accounts, o)
	a.module = o.Routes()
	a.routes = append(a.routes, a.module...)
}

// state adds to the module's the provider people sign in at (its issuer URL: the sign-in page names its host), and,
// connected to kipitid, kipitid's account page, which links back here.
func (a *api) state(_ context.Context, st accounts.State[domain.User]) any {
	out := struct {
		accounts.State[domain.User]
		OIDC    string `json:"oidc,omitempty"`
		Kipitid bool   `json:"kipitid,omitempty"`
		Account string `json:"account,omitempty"`
		// Theme is the look kipitid's admin has the app take, left out for its own.
		Theme   client.Theme `json:"theme,omitzero"`
		Planner bool         `json:"planner,omitempty"`
	}{Planner: a.d.Routes != nil, State: st, OIDC: a.d.OIDC.Issuer, Kipitid: a.d.Kipitid}
	if a.d.Kipitid {
		out.Account = strings.TrimSuffix(a.d.OIDC.Issuer, "/") + "/account?" + url.Values{"from": {a.d.OIDC.ClientID}}.Encode()
	}
	if a.d.Theme != nil {
		out.Theme = a.d.Theme()
	}
	return out
}

// user is the signed-in user: Protect found them on the routes behind the session check; on the public ones, the
// session is read when there is one, and a visitor has none.
func (a *api) user(r *http.Request) (domain.User, bool) {
	if u, _, ok := a.acc.User(r); ok {
		return u, true
	}
	u, _, err := a.d.Accounts.Authenticate(r.Context(), a.acc.SessionToken(r))
	if err != nil && !isSignedOut(err) {
		a.log.Warn("reading the session of a public route", "err", err) // shown as to someone signed out
	}
	return u, err == nil
}

// isSignedOut is whether err is the session check's for a visitor: no session, an ended one, or a banned account's.
func isSignedOut(err error) bool {
	return errors.Is(err, accounts.ErrUnauthorized) || errors.Is(err, accounts.ErrForbidden)
}
