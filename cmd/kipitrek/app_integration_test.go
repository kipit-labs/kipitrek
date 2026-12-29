//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

// These tests drive the real application (wire) over HTTP against PostGIS:
// only email is faked. They are the safety net for refactors: a change that
// keeps behavior keeps them green without editing them.

// inbox keeps the last email sent to each address.
type inbox struct {
	mu   sync.Mutex
	last map[string]string
}

func (b *inbox) Send(_ context.Context, to, _, body string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last[to] = body
	return nil
}

var tokenInLink = regexp.MustCompile(`token=([^\s&"]+)`)

// token is the token of the last link emailed to to, once the emails on their way are sent.
func (a *testApp) token(t *testing.T, to string) string {
	t.Helper()
	a.app.accounts.Wait()
	a.mail.mu.Lock()
	defer a.mail.mu.Unlock()
	m := tokenInLink.FindStringSubmatch(a.mail.last[to])
	if m == nil {
		t.Fatalf("no link emailed to %s: %q", to, a.mail.last[to])
	}
	tok, _ := url.QueryUnescape(m[1])
	return tok
}

type testApp struct {
	url    string
	mail   *inbox
	db     *gorm.DB
	puller *kipitid.Puller
	app    *app
}

// newTestApp serves the real application on the shared database; set changes its config.
func newTestApp(t *testing.T, set ...func(*config.Config)) *testApp {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	if err := postgres.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	// An account that already exists: the instance is set up and its sign-up open, whatever else the database holds.
	seed, err := postgres.NewAccounts(db).CreateUser(ctx, domain.User{Account: accounts.Account{Email: uuid.NewString() + "@test.local", PasswordHash: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Delete(&postgres.UserModel{}, "id = ?", seed.ID) })
	return serve(t, db, set...)
}

// serve serves the real application on db.
func serve(t *testing.T, db *gorm.DB, set ...func(*config.Config)) *testApp {
	t.Helper()
	mail := &inbox{last: map[string]string{}}
	cfg := &config.Config{
		MaxUploadMB:         1,
		RegistrationEnabled: true,
		AppURL:              appURL,
		SecretKey:           "test-secret-key",
	}
	for _, f := range set {
		f(cfg)
	}
	a, err := wire(context.Background(), cfg, db, mail)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.accounts.Wait)
	srv := httptest.NewServer(a.router)
	t.Cleanup(srv.Close)
	return &testApp{url: srv.URL, mail: mail, db: db, puller: a.puller, app: a}
}

// closeDB closes db's pool once the test and its other cleanups (registered later, so run first) are done: a pool
// per test app would otherwise run the database out of connections over repeated runs (-count).
func closeDB(t *testing.T, db *gorm.DB) {
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

// appURL is the app's own URL, where a sign-in provider sends the browser back: it reaches the test server too.
const appURL = "http://kipitrek.test"

// client is one browser: it keeps its own session cookie.
type client struct {
	t     *testing.T
	app   *testApp
	http  *http.Client
	base  string
	email string
	id    string
}

func (a *testApp) visitor(t *testing.T) *client {
	jar, _ := cookiejar.New(nil)
	addr := strings.TrimPrefix(a.url, "http://")
	return &client{t: t, app: a, base: a.url, http: &http.Client{Jar: jar, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
			if to == "kipitrek.test:80" {
				to = addr
			}
			return (&net.Dialer{}).DialContext(ctx, network, to)
		}}}}
}

// do sends a request and decodes a JSON answer into out (when not nil).
func (c *client) do(method, path string, body any, out any, wantStatus int) []byte {
	c.t.Helper()
	var r io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *multipartForm:
		r, ct = &b.buf, b.ct
	default:
		raw, _ := json.Marshal(b)
		r, ct = bytes.NewReader(raw), "application/json"
	}
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
	return raw
}

func (c *client) errorCode(method, path string, body any, wantStatus int) string {
	c.t.Helper()
	var e struct{ Code string }
	c.do(method, path, body, &e, wantStatus)
	return e.Code
}

// me is the signed-in user, as GET /api/me answers.
func (c *client) me() domain.User {
	c.t.Helper()
	var me domain.User
	c.do(http.MethodGet, "/api/me", nil, &me, http.StatusOK)
	return me
}

// stateJSON is GET /api/auth/state: the accounts module's, and kipitrek's provider.
type stateJSON struct {
	accounts.State[domain.User]
	OIDC    string
	Kipitid bool
}

func (c *client) state() stateJSON {
	c.t.Helper()
	var st stateJSON
	c.do(http.MethodGet, "/api/auth/state", nil, &st, http.StatusOK)
	return st
}

type multipartForm struct {
	buf bytes.Buffer
	ct  string
}

func gpxForm(t *testing.T, field, file string) *multipartForm {
	t.Helper()
	data, err := os.ReadFile("../../internal/infrastructure/gpx/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return fileForm(field, file, data)
}

func fileForm(field, file string, data []byte) *multipartForm {
	f := &multipartForm{}
	mw := multipart.NewWriter(&f.buf)
	w, _ := mw.CreateFormFile(field, file)
	_, _ = w.Write(data)
	_ = mw.Close()
	f.ct = mw.FormDataContentType()
	return f
}
