//go:build integration

package main

import (
	"net/http"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
)

// Connected, kipitrek wears the theme kipitid's admin has it take, sign-in page included, from the next sync on. With
// none, or alone, the state has no theme: kipitrek's own colours.
func TestAPITheme(t *testing.T) {
	theme := func(a *testApp) *kipitid.Theme {
		t.Helper()
		var st struct{ Theme *kipitid.Theme }
		a.visitor(t).do("GET", "/api/auth/state", nil, &st, http.StatusOK)
		return st.Theme
	}
	if got := theme(newTestApp(t)); got != nil {
		t.Errorf("alone: %+v", got)
	}
	a, k := connected(t)
	a.sync(t)
	if got := theme(a); got != nil {
		t.Errorf("connected, none to take: %+v", got)
	}
	nord := kipitid.Theme{Accent: "#4c6a92", AccentDark: "#88c0d0", Tint: "#4c566a", Radius: "large"}
	k.SetTheme(nord)
	a.sync(t)
	if got := theme(a); got == nil || *got != nord {
		t.Errorf("connected: %+v, want %+v", got, nord)
	}
}
