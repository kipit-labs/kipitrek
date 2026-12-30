//go:build integration

package main

// Blocks over the API: what each read of kipitrek shows two people one of whom blocked the other, and what they share
// already. AI agents read their person's own hikes alone (TestAPIAgent), so no tool shows anyone else.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// get is the status and body of path, whatever they are.
func (c *client) get(path string) string {
	c.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, c.base+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return fmt.Sprintln(res.StatusCode, string(body))
}

func (c *client) befriend(other *client) {
	c.t.Helper()
	c.do(http.MethodPut, "/api/social/friends/"+other.id, nil, nil, http.StatusOK)
	other.do(http.MethodPut, "/api/social/friends/"+c.id, nil, nil, http.StatusOK)
}

func (c *client) profile(name string, v social.Visibility) {
	c.t.Helper()
	c.do(http.MethodPatch, "/api/me", map[string]string{"name": name, "visibility": string(v)}, nil, http.StatusOK)
}

func (c *client) comment(hike, body string) {
	c.t.Helper()
	c.do(http.MethodPut, "/api/hikes/"+hike+"/kudos", nil, nil, http.StatusNoContent)
	c.do(http.MethodPost, "/api/hikes/"+hike+"/comments", map[string]string{"body": body}, nil, http.StatusCreated)
}

func TestAPIBlocks(t *testing.T) {
	socialtest.RunBlocked(t, func(t *testing.T) socialtest.BlockedFixture {
		a := newTestApp(t)
		host := a.signUp(t)
		host.profile("Host", social.VisibilityPublic)
		type someone struct {
			*client
			hike string // theirs
			with string // the host's, with them on it unless they are private
		}
		people := map[string]someone{}
		// Which hike of the host's, and when: they differ from one person to the next.
		when := regexp.MustCompile(`"createdAt":"[^"]*"`)
		// of reads a path about other's hike, or the one of the host they are on.
		of := func(path string) func(viewer, other string) string {
			return func(viewer, other string) string {
				o := people[other]
				got := people[viewer].get(strings.NewReplacer("{id}", o.id, "{hike}", o.hike, "{with}", o.with, "{mine}", people[viewer].hike).Replace(path))
				if strings.Contains(path, "{with}") {
					got = strings.ReplaceAll(got, o.with, "HIKE")
				}
				return when.ReplaceAllString(got, "")
			}
		}
		reads := []socialtest.BlockedRead{
			{Name: "profile", Read: of("/api/social/people/{id}"), Names: true},
			{Name: "card", Read: of("/api/users/{id}"), Names: true},
		}
		for name, path := range map[string]string{
			"connections": "/api/social/connections", "feed": "/api/feed", "notifications": "/api/notifications",
			"their hikes": "/api/users/{id}/hikes", "their hike": "/api/hikes/{hike}", "comments on theirs": "/api/hikes/{hike}/comments",
			"a hike they are on": "/api/hikes/{with}", "comments on someone else's": "/api/hikes/{with}/comments",
			"comments on mine": "/api/hikes/{mine}/comments",
		} {
			reads = append(reads, socialtest.BlockedRead{Name: name, Read: of(path)})
		}
		slices.SortFunc(reads, func(a, b socialtest.BlockedRead) int { return strings.Compare(a.Name, b.Name) })
		return socialtest.BlockedFixture{
			NewPerson: func(name string, v social.Visibility) string {
				c := a.signUp(t)
				c.profile(name, v)
				p := someone{client: c, hike: c.upload("track.gpx", "").ID, with: host.upload("route.gpx", "?force=true").ID}
				c.comment(p.hike, "mine")
				if v != social.VisibilityPrivate {
					c.befriend(host)
					host.do(http.MethodPut, "/api/hikes/"+p.with+"/participants/"+c.id, nil, nil, http.StatusNoContent)
					c.comment(p.with, "lovely")
				}
				people[c.id] = p
				return c.id
			},
			Befriend: func(x, y string) {
				a, b := people[x], people[y]
				a.befriend(b.client)
				a.comment(b.hike, "nice")
				b.comment(a.hike, "nice too")
			},
			Block: func(x, y string) {
				people[x].do(http.MethodPut, "/api/social/blocks/"+y, nil, nil, http.StatusNoContent)
			},
			Reads: reads,
		}
	})
}

// What names nobody, so RunBlocked can't tell: every page of a hike is closed both ways, counts leave out what is
// hidden, and nothing new starts between the two. Signed out, what is public stays public.
func TestAPIBlockCloses(t *testing.T) {
	a := newTestApp(t)
	ana, bo, cy := a.signUp(t), a.signUp(t), a.signUp(t)
	for _, c := range []*client{ana, bo, cy} {
		c.profile("Hiker", social.VisibilityPublic)
	}
	ana.befriend(bo)
	cy.befriend(ana)
	hikes := map[*client]string{ana: ana.upload("track.gpx", "").ID, bo: bo.upload("track.gpx", "").ID, cy: cy.upload("track.gpx", "").ID}
	bo.comment(hikes[ana], "nice")
	for _, c := range []*client{ana, bo} {
		c.comment(hikes[cy], "nice")
	}
	unread := func(c *client) (n struct{ Count int }) {
		c.do(http.MethodGet, "/api/notifications/unread-count", nil, &n, http.StatusOK)
		return n
	}
	counts := func(viewer *client, hike string, want int) {
		t.Helper()
		var h hikeJSON
		viewer.do(http.MethodGet, "/api/hikes/"+hike, nil, &h, http.StatusOK)
		if h.Interactions == nil || h.Interactions.Kudos != want || h.Interactions.Comments != want {
			t.Errorf("counts %+v, want %d", h.Interactions, want)
		}
	}
	counts(ana, hikes[ana], 1)
	before := unread(ana).Count

	ana.do(http.MethodPut, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent)
	ana.do(http.MethodPut, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent) // again: nothing more
	if code := ana.errorCode(http.MethodPut, "/api/social/blocks/"+ana.id, nil, http.StatusBadRequest); code != social.CodeSelfBlock {
		t.Errorf("blocking herself: %q", code)
	}
	var blocked []personJSON
	ana.do(http.MethodGet, "/api/social/blocks", nil, &blocked, http.StatusOK)
	bo.do(http.MethodGet, "/api/social/blocks", nil, nil, http.StatusOK)
	if len(blocked) != 1 || blocked[0].ID != bo.id {
		t.Errorf("Ana blocked %+v", blocked)
	}
	for viewer, other := range map[*client]*client{ana: bo, bo: ana} {
		for _, page := range []string{"", "/profile", "/gpx", "/card.png", "/summits", "/comments", "/similar"} {
			viewer.do(http.MethodGet, "/api/hikes/"+hikes[other]+page, nil, nil, http.StatusNotFound)
			if page != "/similar" {
				a.visitor(t).do(http.MethodGet, "/api/hikes/"+hikes[other]+page, nil, nil, http.StatusOK)
			}
		}
		for _, page := range []string{"/hikes", "/hikes/tracks"} {
			viewer.do(http.MethodGet, "/api/users/"+other.id+page, nil, nil, http.StatusNotFound)
		}
		viewer.do(http.MethodPut, "/api/hikes/"+hikes[other]+"/kudos", nil, nil, http.StatusNotFound)
		viewer.do(http.MethodPost, "/api/hikes/"+hikes[other]+"/comments", map[string]string{"body": "hey"}, nil, http.StatusNotFound)
		if code := viewer.errorCode(http.MethodPut, "/api/hikes/"+hikes[viewer]+"/participants/"+other.id, nil, http.StatusBadRequest); code != "not_friend" {
			t.Errorf("tagging the other: %q", code)
		}
		counts(viewer, hikes[cy], 1)
	}
	counts(ana, hikes[ana], 0)
	counts(cy, hikes[cy], 2)
	counts(cy, hikes[ana], 0)                          // her page isn't where Bo writes any more, for anyone
	if n := unread(ana).Count; before != 3 || n != 0 { // Bo's kudos, comment and accepting her
		t.Errorf("Ana has %d unread, had %d", n, before)
	}

	// Bo asks to be friends again: they alone know. Unblocked, nothing comes back.
	bo.do(http.MethodPut, "/api/social/friends/"+ana.id, nil, nil, http.StatusOK)
	if got := ana.connections(); len(got.Incoming) != 0 || unread(ana).Count != 0 {
		t.Errorf("Ana hears of Bo's request: %+v", got)
	}
	if got := bo.connections(); len(got.Outgoing) != 1 {
		t.Errorf("Bo's request: %+v", got)
	}
	if code := ana.errorCode(http.MethodPut, "/api/social/friends/"+bo.id, nil, http.StatusBadRequest); code != social.CodeUnblockFirst {
		t.Errorf("Ana asks Bo: %q", code)
	}
	bo.do(http.MethodDelete, "/api/social/blocks/"+ana.id, nil, nil, http.StatusNotFound) // Ana's to lift
	ana.do(http.MethodDelete, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent)
	if x, y := ana.connections(), bo.connections(); len(x.Friends)+len(x.Incoming) != 1 || len(y.Friends)+len(y.Outgoing) != 0 {
		t.Errorf("unblocked: %+v, %+v", x, y)
	}
	bo.do(http.MethodGet, "/api/hikes/"+hikes[ana], nil, nil, http.StatusOK)
	counts(ana, hikes[ana], 1)
}

// A hike two people were on stays both's, in their lists and stats, whoever blocked whom, with who was there; what the
// other wrote on it doesn't show, except to its author.
func TestAPIBlockSharedHike(t *testing.T) {
	for _, byOwner := range []bool{true, false} {
		a := newTestApp(t)
		ana, bo := a.signUp(t), a.signUp(t)
		ana.profile("Ana", social.VisibilityFriends)
		bo.profile("Bo", social.VisibilityFriends)
		ana.befriend(bo)
		h := ana.upload("track.gpx", "").ID
		ana.do(http.MethodPut, "/api/hikes/"+h+"/participants/"+bo.id, nil, nil, http.StatusNoContent)
		blocker, other := ana, bo
		if !byOwner {
			blocker, other = bo, ana
		}
		blocker.do(http.MethodPut, "/api/social/blocks/"+other.id, nil, nil, http.StatusNoContent)
		bo.comment(h, "what a day")
		for viewer, comments := range map[*client]int{ana: 0, bo: 1} {
			var got struct {
				Owner        personJSON
				Participants []personJSON
				Interactions struct{ Comments int }
			}
			viewer.do(http.MethodGet, "/api/hikes/"+h, nil, &got, http.StatusOK)
			if got.Owner.Name != "Ana" || !slices.Equal(ids(got.Participants), []string{bo.id}) || got.Interactions.Comments != comments {
				t.Errorf("blocked by the owner %v: %+v, want %d comments", byOwner, got, comments)
			}
			var list []hikeJSON
			viewer.do(http.MethodGet, "/api/hikes", nil, &list, http.StatusOK)
			var tiles struct{ Hikes map[string]any }
			viewer.do(http.MethodGet, "/api/tiles", nil, &tiles, http.StatusOK)
			if len(list) != 1 || len(tiles.Hikes) != 1 {
				t.Errorf("blocked by the owner %v: %d hikes, %d with tiles", byOwner, len(list), len(tiles.Hikes))
			}
		}
		// Told of nothing by the other any more, the tag of before included.
		if got := bo.get("/api/notifications") + ana.get("/api/notifications"); strings.Contains(got, h) {
			t.Errorf("notified by the other: %s", got)
		}
		bo.do(http.MethodDelete, "/api/hikes/"+h+"/participants/"+bo.id, nil, nil, http.StatusNoContent)
		bo.do(http.MethodGet, "/api/hikes/"+h, nil, nil, http.StatusNotFound)
	}
}

// Connected, a block made here is kipitid's and one made in another app comes back, ending the friendship; an account
// not linked is blocked here alone. Pictures are served from kipitid, their version alone, to who is signed in.
func TestAPIKipitidBlocksAndPictures(t *testing.T) {
	a, k := connected(t)
	anaAt, boAt := person(k, "Ana"), person(k, "Bo")
	anaAt.Picture = "v1"
	k.SetUser(anaAt)
	a.sync(t)
	ana, bo := a.join(t, k, anaAt), a.join(t, k, boAt)
	if err := k.Befriend(anaAt.Subject, boAt.Subject, true); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	picture := "/api/social/people/" + ana.id + "/picture?v="
	if got := bo.do(http.MethodGet, picture+"v1", nil, nil, http.StatusOK); string(got) != string(clienttest.Picture("v1")) {
		t.Errorf("Ana's picture is %q", got)
	}
	var h hikeJSON
	if h = ana.upload("track.gpx", ""); ana.me().Picture != "v1" {
		t.Errorf("Ana is %+v", ana.me())
	}
	bo.comment(h.ID, "nice")
	for _, page := range []string{"/api/social/people/" + ana.id, "/api/users/" + ana.id, "/api/hikes/" + h.ID, "/api/feed", "/api/social/connections"} {
		if got := bo.get(page); !strings.Contains(got, `"picture":"v1"`) {
			t.Errorf("%s has no picture: %s", page, got)
		}
	}
	bo.do(http.MethodPut, "/api/hikes/"+h.ID+"/kudos", nil, nil, http.StatusNoContent)
	for page, at := range map[string]string{"/api/social/people/" + ana.id: anaAt.Subject, "/api/users/" + ana.id: anaAt.Subject,
		"/api/hikes/" + h.ID: anaAt.Subject, "/api/feed": anaAt.Subject, "/api/social/connections": anaAt.Subject, "/api/me": boAt.Subject,
		"/api/hikes/" + h.ID + "/comments": boAt.Subject} {
		if got := bo.get(page); !strings.Contains(got, `"avatarId":"`+at+`"`) {
			t.Errorf("%s has no avatar id: %s", page, got)
		}
	}
	if got := ana.get("/api/notifications"); !strings.Contains(got, `"avatarId":"`+boAt.Subject+`"`) {
		t.Errorf("Bo's notification has no avatar id: %s", got)
	}
	bo.do(http.MethodGet, picture+"v0", nil, nil, http.StatusNotFound)
	bo.do(http.MethodGet, "/api/social/people/"+bo.id+"/picture?v=v1", nil, nil, http.StatusNotFound)
	a.visitor(t).do(http.MethodGet, picture+"v1", nil, nil, http.StatusUnauthorized)
	anaAt.Picture = ""
	k.SetUser(anaAt)
	a.sync(t)
	bo.do(http.MethodGet, picture+"v1", nil, nil, http.StatusNotFound)
	if got := bo.get("/api/users/" + ana.id); strings.Contains(got, "picture") {
		t.Errorf("removed at kipitid, still %s", got)
	}

	ana.do(http.MethodPut, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent)
	if bs := k.Blocks(); len(bs) != 1 || bs[0].Blocker != anaAt.Subject || bs[0].Blocked != boAt.Subject || len(k.Friendships()) != 0 {
		t.Errorf("kipitid has %+v and %+v", bs, k.Friendships())
	}
	bo.do(http.MethodGet, "/api/hikes/"+h.ID, nil, nil, http.StatusNotFound)
	if err := k.Unblock(anaAt.Subject, boAt.Subject); err != nil {
		t.Fatal(err)
	}
	if err := k.Block(boAt.Subject, anaAt.Subject); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	var list []personJSON
	bo.do(http.MethodGet, "/api/social/blocks", nil, &list, http.StatusOK)
	if len(list) != 1 || list[0].ID != ana.id {
		t.Errorf("Bo blocked %+v", list)
	}
	ana.do(http.MethodGet, "/api/social/blocks", nil, &list, http.StatusOK)
	if len(list) != 0 {
		t.Errorf("Ana blocked %+v", list)
	}

	dee := a.signUp(t)
	bo.do(http.MethodPut, "/api/social/blocks/"+dee.id, nil, nil, http.StatusNoContent)
	dee.do(http.MethodPut, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent)
	k.NewEpoch() // a snapshot, which doesn't know them
	a.sync(t)
	bo.do(http.MethodGet, "/api/social/blocks", nil, &list, http.StatusOK)
	if len(list) != 2 || len(k.Blocks()) != 1 {
		t.Errorf("Bo blocked %+v here, %+v at kipitid", list, k.Blocks())
	}
	bo.do(http.MethodDelete, "/api/social/blocks/"+dee.id, nil, nil, http.StatusNoContent)
	dee.do(http.MethodDelete, "/api/social/blocks/"+bo.id, nil, nil, http.StatusNoContent)
}
