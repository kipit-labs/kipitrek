//go:build integration

package main

// AI agents: connecting one by signing in, and what its tools read and change. The MCP SDK's own client calls them.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

const (
	localURL      = "http://localhost"
	agentRedirect = "http://localhost:7/callback"
	agentVerifier = "a-verifier-of-at-least-forty-three-characters-0123"
)

// atLocalhost makes the app one of this machine: only such an app fetches agentHost's document.
func atLocalhost(c *config.Config) { c.AppURL = localURL }

// agentHost serves the document an agent describes itself with.
func agentHost(t *testing.T) (clientID string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "http://" + r.Host + "/client.json", "client_name": "Test agent",
			"redirect_uris": []string{"http://localhost/callback"}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/client.json"
}

// connectAgent has c let an agent in with scopes, and is the access token the agent gets.
func connectAgent(c *client, clientID string, scopes ...string) string {
	c.t.Helper()
	sum := sha256.Sum256([]byte(agentVerifier))
	ask := map[string]string{"response_type": "code", "client_id": clientID, "redirect_uri": agentRedirect, "state": "st", "scope": "read write",
		"resource": localURL + "/mcp", "code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256"}
	var to struct{ Redirect string }
	c.do(http.MethodPost, "/api/me/agents", map[string]any{"request": ask, "scopes": scopes}, &to, http.StatusOK)
	back, err := url.Parse(to.Redirect)
	if err != nil || back.Query().Get("state") != "st" {
		c.t.Fatalf("back to the agent at %q", to.Redirect)
	}
	res, err := http.PostForm(c.app.url+"/api/auth/agents/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID},
		"code": {back.Query().Get("code")}, "redirect_uri": {agentRedirect}, "code_verifier": {agentVerifier}, "resource": {localURL + "/mcp"}})
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Token string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != http.StatusOK {
		c.t.Fatalf("tokens: %d %v", res.StatusCode, err)
	}
	return out.Token
}

// bearer sends an agent's token with every request.
type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func (a *testApp) dial(t *testing.T, token string) (*mcp.ClientSession, error) {
	return mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(),
		&mcp.StreamableClientTransport{Endpoint: a.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}, DisableStandaloneSSE: true}, nil)
}

// mcpClient is an agent talking to the app's tools with its token.
type mcpClient struct {
	t *testing.T
	s *mcp.ClientSession
}

func (a *testApp) agent(t *testing.T, token string) mcpClient {
	t.Helper()
	s, err := a.dial(t, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return mcpClient{t, s}
}

func (c mcpClient) tools() []string {
	c.t.Helper()
	res, err := c.s.ListTools(c.t.Context(), nil)
	if err != nil {
		c.t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func (c mcpClient) result(tool string, in map[string]any) (res *mcp.CallToolResult, said string) {
	c.t.Helper()
	res, err := c.s.CallTool(c.t.Context(), &mcp.CallToolParams{Name: tool, Arguments: in})
	if err != nil {
		c.t.Fatalf("%s: %v", tool, err)
	}
	for _, part := range res.Content {
		if text, ok := part.(*mcp.TextContent); ok {
			said += text.Text
		}
	}
	return res, said
}

// call calls a tool, decodes what it answers, and returns it raw.
func (c mcpClient) call(tool string, in map[string]any, out any) string {
	c.t.Helper()
	res, said := c.result(tool, in)
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, out); res.IsError || err != nil {
		c.t.Fatalf("%s: %v: %s", tool, err, said)
	}
	return string(raw)
}

// refused checks that a tool refuses, saying part.
func (c mcpClient) refused(tool string, in map[string]any, part string) {
	c.t.Helper()
	if res, said := c.result(tool, in); !res.IsError || !strings.Contains(said, part) {
		c.t.Errorf("%s %v: error %v, %q; want %q", tool, in, res.IsError, said, part)
	}
}

type toolHike struct {
	ID, Name, Date, Notes string
	DistanceKm, GainM     float64
	Labels                []string
	Summits               []struct{ Name string }
}

type toolList struct {
	Hikes  []toolHike
	Totals struct {
		Hikes      int
		DistanceKm float64
	}
	Next int
}

// Ana connects an agent: it reads her hikes and renames one. It reaches neither the hike a friend tagged her on nor
// anyone else's, is never told where a hike went, and once disconnected reaches nothing.
func TestAPIAgent(t *testing.T) {
	a := newTestApp(t, atLocalhost)
	ana, bo := a.signUp(t), a.signUp(t)
	mine := ana.upload("track.gpx", "")
	planned := ana.upload("no_time_no_ele.gpx", "?planned=true")
	bos := bo.upload("track.gpx", "")
	ana.do(http.MethodPut, "/api/social/friends/"+bo.id, nil, nil, http.StatusOK)
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, nil, http.StatusOK)
	bo.do(http.MethodPut, "/api/hikes/"+bos.ID+"/participants/"+ana.id, nil, nil, http.StatusNoContent)
	host := agentHost(t)

	if _, err := a.dial(t, "guess"); err == nil {
		t.Fatal("a made-up token connects")
	}
	token := connectAgent(ana, host, "read", "write")
	c := a.agent(t, token)

	var all []string
	var list toolList
	all = append(all, c.call("list_hikes", nil, &list))
	if len(list.Hikes) != 1 || list.Hikes[0].ID != mine.ID || list.Totals.Hikes != 1 || list.Totals.DistanceKm != list.Hikes[0].DistanceKm {
		t.Fatalf("listed %+v, want only %s", list, mine.ID)
	}
	day := list.Hikes[0].Date
	if c.call("list_hikes", map[string]any{"from": day, "to": day}, &list); len(list.Hikes) != 1 {
		t.Errorf("on its own day: %+v", list)
	}
	c.call("list_hikes", map[string]any{"planned": true}, &list)
	if len(list.Hikes) != 1 || list.Hikes[0].ID != planned.ID {
		t.Errorf("planned %+v", list)
	}

	// A peak on the track, and what the tools say of it.
	peak := postgres.PeakModel{ID: time.Now().UnixNano(), Name: "Pic " + uuid.NewString()}
	if err := a.db.Exec(`INSERT INTO peaks (id, name, ele_m, geom) SELECT ?, ?, 2000, ST_Force2D(ST_StartPoint(ST_GeometryN(geom::geometry, 1)))
		FROM hikes WHERE id = ?`, peak.ID, peak.Name, mine.ID).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Exec("DELETE FROM peaks WHERE id = ?", peak.ID) })
	var h toolHike
	all = append(all, c.call("get_hike", map[string]any{"id": mine.ID}, &h))
	if !slices.ContainsFunc(h.Summits, func(s struct{ Name string }) bool { return s.Name == peak.Name }) {
		t.Errorf("get_hike %+v, want %s among its summits", h, peak.Name)
	}
	var summits struct {
		Summits []struct {
			Name  string
			Times int
		}
	}
	all = append(all, c.call("list_summits", nil, &summits))
	for _, s := range summits.Summits {
		if s.Name == peak.Name && s.Times != 1 {
			t.Errorf("%s reached %d times: Bo's hike counts", s.Name, s.Times)
		}
	}
	if len(summits.Summits) == 0 {
		t.Error("no summits")
	}
	if c.call("list_summits", map[string]any{"year": 1999}, &summits); len(summits.Summits) != 0 {
		t.Errorf("summits of 1999: %+v", summits)
	}
	var stats struct {
		Totals  struct{ Hikes int }
		Periods []struct{ Period string }
		Records struct{ Longest toolHike }
	}
	all = append(all, c.call("hike_stats", nil, &stats))
	if stats.Totals.Hikes != 1 || len(stats.Periods) != 1 || stats.Periods[0].Period != day[:4] || stats.Records.Longest.ID != mine.ID {
		t.Errorf("stats %+v", stats)
	}
	for _, said := range all {
		for _, word := range []string{"lon", "lat", "bounds", "segments", "tiles", bos.ID, bo.id, bo.email} {
			if strings.Contains(said, `"`+word+`"`) {
				t.Errorf("a tool tells %s: %s", word, said)
			}
		}
	}

	var changed struct{ Was, Now toolHike }
	c.call("update_hike", map[string]any{"id": mine.ID, "name": "Tour du lac", "labels": []string{"Snow"}}, &changed)
	if changed.Was.Name != mine.Name || changed.Now.Name != "Tour du lac" || !slices.Equal(changed.Now.Labels, []string{"snow"}) {
		t.Errorf("changed %+v", changed)
	}
	var app hikeJSON
	if ana.do(http.MethodGet, "/api/hikes/"+mine.ID, nil, &app, http.StatusOK); app.Name != "Tour du lac" {
		t.Errorf("in the app: %q", app.Name)
	}
	const notHers = "no such hike of theirs"
	for _, id := range []string{bos.ID, uuid.NewString(), "nope"} {
		c.refused("get_hike", map[string]any{"id": id}, notHers)
		c.refused("update_hike", map[string]any{"id": id, "name": "Mine now"}, notHers)
	}
	c.refused("update_hike", map[string]any{"id": mine.ID, "name": " "}, "must not be empty")
	c.refused("update_hike", map[string]any{"id": mine.ID}, "give a name")
	c.refused("list_hikes", map[string]any{"from": "last summer"}, "from must be a date")
	c.refused("list_hikes", map[string]any{"to": "2026"}, "to must be a date")
	c.refused("list_hikes", map[string]any{"sort": "beauty"}, "sort must be")
	c.refused("list_hikes", map[string]any{"offset": -1}, "negative")
	c.refused("hike_stats", map[string]any{"year": 26000}, "four digits")

	reads := []string{"get_hike", "hike_stats", "list_hikes", "list_summits"}
	if got := a.agent(t, connectAgent(bo, host, "read")).tools(); !slices.Equal(got, reads) {
		t.Errorf("granted to read, tools = %v", got)
	}
	if got := a.agent(t, connectAgent(bo, host, "write")).tools(); !slices.Equal(got, []string{"update_hike"}) {
		t.Errorf("granted to write, tools = %v", got)
	}

	var agents []struct{ ID string }
	ana.do(http.MethodGet, "/api/me/agents", nil, &agents, http.StatusOK)
	if len(agents) != 1 {
		t.Fatalf("agents %+v", agents)
	}
	bo.do(http.MethodDelete, "/api/me/agents/"+agents[0].ID, nil, nil, http.StatusNotFound)
	ana.do(http.MethodDelete, "/api/me/agents/"+agents[0].ID, nil, nil, http.StatusNoContent)
	if _, err := a.dial(t, token); err == nil {
		t.Error("disconnected, it still connects")
	}
}

// Whatever ends a person's sessions ends their agents: a new password here, a sign-out everywhere or a ban at kipitid.
func TestAPIAgentEndsWithSessions(t *testing.T) {
	host := agentHost(t)
	ends := func(a *testApp, c *client, what string, end func()) {
		t.Helper()
		token := connectAgent(c, host, "read")
		a.agent(t, token)
		end()
		if _, err := a.dial(t, token); err == nil {
			t.Errorf("after %s, the agent still connects", what)
		}
	}
	a := newTestApp(t, atLocalhost)
	ana := a.signUp(t)
	ends(a, ana, "a new password", func() {
		ana.do(http.MethodPut, "/api/me/password", map[string]string{"currentPassword": password, "password": "another good password"}, nil, http.StatusNoContent)
	})

	k := clienttest.NewKipitid(t, "kipitrek", oidcSecret)
	first := newTestApp(t, withOIDC(k.Provider, false))
	t.Cleanup(func() {
		first.db.Exec("DELETE FROM users WHERE id IN (SELECT user_id FROM identities WHERE issuer = ?)", k.URL)
		first.db.Exec("DELETE FROM kipitid_cursors WHERE issuer = ?", k.URL)
	})
	cy := person(k, "Cy")
	first.sync(t)
	// Signed in at kipitrek.test, where kipitid sends the browser back; the agent connects to the same accounts at localhost.
	local := serve(t, first.db, withOIDC(k.Provider, false), atLocalhost)
	signIn := func() *client {
		b := first.join(t, k, cy)
		moved := local.visitor(t)
		u, _ := url.Parse(b.base)
		moved.http.Jar.SetCookies(&url.URL{Scheme: "http", Host: "127.0.0.1"}, b.http.Jar.Cookies(u))
		return moved
	}
	ends(local, signIn(), "a sign-out everywhere", func() { k.SignOutEverywhere(cy.Subject); local.sync(t) })
	ends(local, signIn(), "a ban", func() {
		k.SetUser(kipitid.User{Subject: cy.Subject, Name: "Cy", Banned: true})
		local.sync(t)
	})
}
