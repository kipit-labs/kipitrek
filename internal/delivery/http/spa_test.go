package http

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func testRouter(t *testing.T) http.Handler {
	return NewRouter(Deps{
		Accounts: fakeAccounts(t, nil, map[string][]string{"good": nil}),
		AppURL:   "https://hikes.example/",
		Static: fstest.MapFS{
			"index.html":   {Data: []byte("app")},
			"home.html":    {Data: []byte(`home <link rel="canonical" href="{{APP_URL}}/">`)},
			"home.fr.html": {Data: []byte(`home fr`)},
		},
	})
}

func get(h http.Handler, path, session string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: "kipitrek_session", Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRootServesHomeToVisitors(t *testing.T) {
	h := testRouter(t)
	for _, session := range []string{"", "stale"} {
		rec := get(h, "/", session)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != http.StatusOK || !strings.HasPrefix(string(body), "home") {
			t.Fatalf("session %q: got %d %q, want the home page", session, rec.Code, body)
		}
		if !strings.Contains(string(body), `href="https://hikes.example/"`) {
			t.Errorf("APP_URL not substituted: %q", body)
		}
		if rec.Header().Get("Vary") != "Cookie, Accept-Language" {
			t.Errorf("Vary = %q, want Cookie, Accept-Language", rec.Header().Get("Vary"))
		}
	}
}

func TestRootServesAppToSignedInUsers(t *testing.T) {
	rec := get(testRouter(t), "/", "good")
	if body := rec.Body.String(); rec.Code != http.StatusOK || body != "app" {
		t.Fatalf("got %d %q, want the app", rec.Code, body)
	}
}

func TestClientRoutesServeApp(t *testing.T) {
	rec := get(testRouter(t), "/calendar", "")
	if body := rec.Body.String(); body != "app" {
		t.Fatalf("got %q, want the app", body)
	}
}

func TestHomeFileRedirectsToRoot(t *testing.T) {
	rec := get(testRouter(t), "/home.html", "")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d to %q, want a redirect to /", rec.Code, rec.Header().Get("Location"))
	}
}

func TestSitemapAndRobots(t *testing.T) {
	h := testRouter(t)
	if body := get(h, "/sitemap.xml", "").Body.String(); !strings.Contains(body, "<loc>https://hikes.example/</loc>") {
		t.Errorf("sitemap: %q", body)
	}
	if body := get(h, "/robots.txt", "").Body.String(); !strings.Contains(body, "Sitemap: https://hikes.example/sitemap.xml") {
		t.Errorf("robots: %q", body)
	}
}

func TestRootServesHomeInTheVisitorsLanguage(t *testing.T) {
	h := testRouter(t)
	serve := func(cookie, acceptLanguage string) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "lang", Value: cookie})
		}
		req.Header.Set("Accept-Language", acceptLanguage)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	for _, c := range []struct{ cookie, accept, want string }{
		{"", "", "home <"},
		{"", "fr-FR,fr;q=0.9,en;q=0.8", "home fr"},
		{"", "de-DE,en;q=0.5", "home <"},
		{"en", "fr-FR", "home <"},
		{"fr", "en-US", "home fr"},
		{"xx", "", "home <"},
	} {
		if got := serve(c.cookie, c.accept); !strings.HasPrefix(got, c.want) {
			t.Errorf("cookie %q, Accept-Language %q: got %q, want %q…", c.cookie, c.accept, got, c.want)
		}
	}
}

func TestRootLangParamSetsCookie(t *testing.T) {
	rec := get(testRouter(t), "/?lang=fr", "")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d to %q, want a redirect to /", rec.Code, rec.Header().Get("Location"))
	}
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Name != "lang" || c[0].Value != "fr" {
		t.Errorf("cookies = %v, want lang=fr", c)
	}
	if rec := get(testRouter(t), "/?lang=xx", ""); rec.Code != http.StatusOK {
		t.Errorf("unknown language: got %d, want the home page", rec.Code)
	}
}

func TestLanguageHomeFileRedirectsToRoot(t *testing.T) {
	if rec := get(testRouter(t), "/home.fr.html", ""); rec.Code != http.StatusMovedPermanently {
		t.Fatalf("got %d, want a redirect", rec.Code)
	}
}

// The root page reads the session like the API does: refreshing it keeps the client's IP.
func TestRootKeepsTheSessionsIP(t *testing.T) {
	ctx := context.Background()
	store := accountstest.NewFake[domain.User](accountOf, time.Now)
	u, err := store.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "ana@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := store.CreateSession(ctx, accounts.Session{ID: uuid.NewString(), TokenHash: accounts.HashToken("good"), UserID: u.ID,
		CreatedAt: old, LastUsedAt: old, ExpiresAt: time.Now().Add(time.Hour), IP: "192.0.2.9"}); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(Deps{Accounts: accounts.New[domain.User](store, accounts.Options[domain.User]{Account: accountOf,
		Hasher: accountstest.Hasher{}, Mailer: &accountstest.Mailer{}, Name: "kipitrek"}),
		Static: fstest.MapFS{"index.html": {Data: []byte("app")}, "home.html": {Data: []byte("home")}}})
	if body := get(h, "/", "good").Body.String(); body != "app" {
		t.Fatalf("got %q, want the app", body)
	}
	if s, err := store.GetSession(ctx, accounts.HashToken("good")); err != nil || s.IP != "192.0.2.1" {
		t.Errorf("session after the root page: %+v, %v; want the client's IP, 192.0.2.1", s, err)
	}
}
