package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/middleware"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/auth"
)

// oidcService signs in whoever the provider vouches for, except the emails in local, which need linking with the
// password "right".
type oidcService struct {
	authService
	mu     sync.Mutex
	local  map[string]bool
	err    error
	linked []auth.Identity
}

func (s *oidcService) SignInOIDC(_ context.Context, id auth.Identity) (string, *domain.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return "", nil, s.err
	}
	if s.local[id.Email] {
		return "", nil, domain.ErrLinkRequired
	}
	return "tok-" + id.Subject, &domain.Session{ExpiresAt: sessionExpiry}, nil
}

func (s *oidcService) LinkOIDC(_ context.Context, id auth.Identity, password string) (string, *domain.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if password != "right" {
		return "", nil, domain.ErrInvalidCredentials
	}
	s.linked = append(s.linked, id)
	delete(s.local, id.Email)
	return "tok-linked-" + id.Subject, &domain.Session{ExpiresAt: sessionExpiry}, nil
}

func (s *oidcService) Logout(context.Context, string) (string, error) { return "id-token", nil }

type oidcEnv struct {
	idp *clienttest.Provider
	svc *oidcService
	url string
}

func newOIDCEnv(t *testing.T) *oidcEnv {
	t.Helper()
	e := &oidcEnv{idp: clienttest.New(t, "kipitrek", "trek-secret"), svc: &oidcService{local: map[string]bool{}}}
	r := chi.NewRouter()
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	e.url = srv.URL
	authH := NewAuthHandler(e.svc, false)
	h := NewOIDCHandler(e.svc, authH, client.Config{Issuer: e.idp.URL, ClientID: "kipitrek", ClientSecret: "trek-secret", AppURL: srv.URL})
	r.Get(client.StartPath, h.Start)
	r.Get(client.CallbackPath, h.Callback)
	r.Get(client.LinkPath, h.PendingLink)
	r.Post(client.LinkPath, h.Link)
	r.Delete(client.LinkPath, h.CancelLink)
	r.Post("/api/auth/logout", authH.Logout)
	r.Get(client.LinkPath+"/key", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, h.LinkKey(r)) })
	r.Get("/*", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "page") })
	return e
}

type browserClient struct {
	t    *testing.T
	base string
	http *http.Client
}

func (e *oidcEnv) browser(t *testing.T) *browserClient {
	jar, _ := cookiejar.New(nil)
	return &browserClient{t: t, base: e.url, http: &http.Client{Jar: jar}}
}

// visit GETs path following redirects, and returns where it landed.
func (b *browserClient) visit(path string) *url.URL {
	b.t.Helper()
	res, err := b.http.Get(b.base + path)
	if err != nil {
		b.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.Request.URL
}

func (b *browserClient) do(method, path, body string) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest(method, b.base+path, strings.NewReader(body))
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (b *browserClient) cookie(name string) string {
	u, _ := url.Parse(b.base + client.LinkPath)
	for _, c := range b.http.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// The provider's sign-in starts a session and lands on the page it started from; signing out answers where to sign
// out at the provider too.
func TestOIDCSignIn(t *testing.T) {
	e := newOIDCEnv(t)
	e.idp.SignIn(&clienttest.User{Subject: "sub-ana", Email: "ana@x.y"})
	b := e.browser(t)
	if at := b.visit(client.StartPath + "?next=/hikes"); at.Path != "/hikes" {
		t.Fatalf("landed on %s", at)
	}
	if got := b.cookie(middleware.SessionCookie); got != "tok-sub-ana" {
		t.Errorf("session cookie %q", got)
	}
	status, body := b.do(http.MethodPost, "/api/auth/logout", "")
	var out struct{ Redirect string }
	if _ = json.Unmarshal([]byte(body), &out); status != http.StatusOK || !strings.HasPrefix(out.Redirect, e.idp.URL+"/end_session?") {
		t.Errorf("logout = %d %s", status, body)
	}
}

// A sign-in that fails lands on the sign-in page with its code.
func TestOIDCSignInFails(t *testing.T) {
	e := newOIDCEnv(t)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "oidc_refused"}, // no one signed in at the provider
		{domain.ErrOIDCEmailTaken, "oidc_email_taken"},
		{&domain.BannedError{Reason: "spam"}, "banned"},
		{context.DeadlineExceeded, "internal"},
	} {
		if tc.err != nil {
			e.idp.SignIn(&clienttest.User{Subject: "sub-ana", Email: "ana@x.y"})
		}
		e.svc.err = tc.err
		if at := e.browser(t).visit(client.StartPath); at.Path != "/login" || at.Query().Get("error") != tc.want {
			t.Errorf("%v: landed on %s, want %s", tc.err, at, tc.want)
		}
	}
}

// A sign-in with the email of an account made here waits for its password in this browser only; a wrong one keeps
// it waiting, the right one links and signs in, once.
func TestOIDCLink(t *testing.T) {
	e := newOIDCEnv(t)
	e.svc.local["ana@x.y"] = true
	e.idp.SignIn(&clienttest.User{Subject: "sub-ana", Email: "ana@x.y", Name: "Ana"})
	b := e.browser(t)
	if at := b.visit(client.StartPath); at.Path != "/link-account" {
		t.Fatalf("landed on %s", at)
	}
	if b.cookie(middleware.SessionCookie) != "" {
		t.Fatal("signed in before linking")
	}
	if status, body := b.do(http.MethodGet, client.LinkPath, ""); status != http.StatusOK || body != `{"email":"ana@x.y"}`+"\n" {
		t.Errorf("pending = %d %s", status, body)
	}
	if _, key := b.do(http.MethodGet, client.LinkPath+"/key", ""); key != "ana@x.y" {
		t.Errorf("limiter key %q", key)
	}
	if status, _ := e.browser(t).do(http.MethodGet, client.LinkPath, ""); status != http.StatusGone {
		t.Errorf("another browser's pending: %d", status)
	}
	if status, body := b.do(http.MethodPost, client.LinkPath, `{"password":"wrong"}`); status != http.StatusUnauthorized ||
		!strings.Contains(body, "invalid_credentials") {
		t.Errorf("wrong password = %d %s", status, body)
	}
	if status, _ := b.do(http.MethodPost, client.LinkPath, `{"password":"right"}`); status != http.StatusNoContent {
		t.Fatalf("right password = %d", status)
	}
	if got := b.cookie(middleware.SessionCookie); got != "tok-linked-sub-ana" || b.cookie("kipitid_link") != "" {
		t.Errorf("session %q, link cookie %q", got, b.cookie("kipitid_link"))
	}
	if len(e.svc.linked) != 1 || e.svc.linked[0].Subject != "sub-ana" || e.svc.linked[0].Name != "Ana" {
		t.Errorf("linked %+v", e.svc.linked)
	}
	if status, body := b.do(http.MethodPost, client.LinkPath, `{"password":"right"}`); status != http.StatusGone ||
		!strings.Contains(body, "link_expired") {
		t.Errorf("linked twice: %d %s", status, body)
	}
	if status, _ := b.do(http.MethodPost, client.LinkPath, `{`); status != http.StatusBadRequest {
		t.Errorf("a bad body: %d", status)
	}
}

// Not linking ends the waiting sign-in: nothing is linked and no one is signed in.
func TestOIDCCancelLink(t *testing.T) {
	e := newOIDCEnv(t)
	e.svc.local["ana@x.y"] = true
	e.idp.SignIn(&clienttest.User{Subject: "sub-ana", Email: "ana@x.y"})
	b := e.browser(t)
	b.visit(client.StartPath)
	if status, _ := b.do(http.MethodDelete, client.LinkPath, ""); status != http.StatusNoContent {
		t.Fatalf("cancel = %d", status)
	}
	if status, _ := b.do(http.MethodPost, client.LinkPath, `{"password":"right"}`); status != http.StatusGone || len(e.svc.linked) != 0 {
		t.Errorf("linked after cancelling: %d %+v", status, e.svc.linked)
	}
	if _, key := b.do(http.MethodGet, client.LinkPath+"/key", ""); key != "" {
		t.Errorf("limiter key %q", key)
	}
}
