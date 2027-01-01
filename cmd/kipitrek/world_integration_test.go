//go:build integration

package main

// What other kipit apps ask kipitrek as a person, with a pass from kipitid.

import (
	"net/http"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

// passed is another app's server, holding token.
func (a *testApp) passed(t *testing.T, token string) *client {
	t.Helper()
	c := a.visitor(t)
	c.http = &http.Client{Transport: bearer(token)}
	return c
}

func (a *testApp) as(t *testing.T, k *clienttest.Kipitid, u kipitid.User) *client {
	t.Helper()
	return a.passed(t, k.PassFrom("kipitogether", u.Subject, false))
}

func TestAPIWorldPlannedHikes(t *testing.T) {
	a, k := connected(t)
	var which struct{ App string }
	a.visitor(t).do(http.MethodGet, "/api/world/v1/app", nil, &which, http.StatusOK)
	if which.App != "kipitrek" {
		t.Errorf("app %q", which.App)
	}
	ana, bo := person(k, "Ana"), person(k, "Bo")
	a.sync(t)
	here := a.join(t, k, ana)
	walked := here.upload("track.gpx", "")
	plan := here.upload("route.gpx", "?planned=true")
	flat := here.upload("no_time_no_ele.gpx", "?planned=true")

	var list []plannedJSON
	a.as(t, k, ana).do(http.MethodGet, "/api/world/v1/hikes", nil, &list, http.StatusOK)
	if len(list) != 2 {
		t.Fatalf("planned %+v", list)
	}
	byID := map[string]plannedJSON{list[0].ID: list[0], list[1].ID: list[1]}
	if got := byID[plan.ID]; got.Name != "Planned route" || got.DistanceM != plan.DistanceM || got.WalkS < 900 || got.WalkS > 3600 ||
		got.ElevationGainM != 60 || got.MaxEleM == nil || *got.MaxEleM != 260 || len(got.Profile) != 2 || got.Profile[1][1] != 260 || got.Near != [2]float64{5.405, 43.505} || got.Track != nil {
		t.Errorf("listed %+v", got)
	}
	if got := byID[flat.ID]; got.Profile != nil || got.MaxEleM != nil || got.WalkS == 0 {
		t.Errorf("without heights %+v", got)
	}
	var one plannedJSON
	a.as(t, k, ana).do(http.MethodGet, "/api/world/v1/hikes/"+plan.ID, nil, &one, http.StatusOK)
	if len(one.Track) != 1 || len(one.Track[0]) != 2 || one.Track[0][0][0] != 5.4 || one.Track[0][0][1] != 43.5 || one.Track[0][0][2] != 200 {
		t.Errorf("track %+v", one.Track)
	}

	// A walked hike, someone else's, and no hike at all look the same.
	for _, id := range []string{walked.ID, "nothing"} {
		a.as(t, k, ana).do(http.MethodGet, "/api/world/v1/hikes/"+id, nil, nil, http.StatusNotFound)
	}
	a.join(t, k, bo)
	a.as(t, k, bo).do(http.MethodGet, "/api/world/v1/hikes/"+plan.ID, nil, nil, http.StatusNotFound)
	a.as(t, k, bo).do(http.MethodGet, "/api/world/v1/hikes", nil, &list, http.StatusOK)
	if len(list) != 0 {
		t.Errorf("bo's %+v", list)
	}
}

func TestAPIWorldRefuses(t *testing.T) {
	a, k := connected(t)
	ana := person(k, "Ana")
	a.sync(t)
	a.join(t, k, ana)
	const path = "/api/world/v1/hikes"
	a.as(t, k, ana).do(http.MethodGet, path, nil, nil, http.StatusOK)
	for name, token := range map[string]string{"nobody": k.PassFrom("kipitogether", "sub-nobody", false), "not a pass": "x.y.z", "empty": ""} {
		if code := a.passed(t, token).errorCode(http.MethodGet, path, nil, http.StatusUnauthorized); code != "unauthorized" {
			t.Errorf("%s: %q", name, code)
		}
	}
	k.SetUser(kipitid.User{Subject: ana.Subject, Name: "Ana", Banned: true})
	a.sync(t)
	a.as(t, k, ana).do(http.MethodGet, path, nil, nil, http.StatusUnauthorized)

	// Not connected to kipitid, there is no such route.
	alone := newTestApp(t)
	alone.visitor(t).do(http.MethodGet, "/api/world/v1/app", nil, nil, http.StatusUnauthorized)
}

type plannedJSON struct {
	ID, Name                         string
	DistanceM, ElevationGainM, WalkS float64
	MaxEleM                          *float64
	Near                             [2]float64
	Profile                          [][2]float64
	Track                            [][][]float64
}
