package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/client"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Every domain error reaches the client as a stable status and code, wrapped
// or not; anything else is a 500 that does not leak its message.
func TestWriteErrorMapsDomainErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{&domain.ValidationError{Field: "name", Message: "too long", Code: "name_too_long"}, http.StatusBadRequest, "name_too_long"},
		{accounts.Banned("spam"), http.StatusForbidden, "banned"},
		{accounts.ErrEmailDisabled, http.StatusBadRequest, "email_disabled"},
		{accounts.ErrRegistrationClosed, http.StatusForbidden, "registration_closed"},
		{accounts.ErrWrongCredentials, http.StatusUnauthorized, "invalid_credentials"},
		{accounts.ErrEmailTaken, http.StatusConflict, "email_taken"},
		{accounts.ErrLocked, http.StatusTooManyRequests, accounts.CodeAccountLocked},
		{accountshttp.ErrBody, http.StatusBadRequest, accountshttp.CodeInvalidBody},
		{accounts.ErrNotFound, http.StatusNotFound, "not_found"},
		{accounts.ErrConflict, http.StatusConflict, "conflict"},
		{fmt.Errorf("%w: bad", accounts.ErrInvalid), http.StatusBadRequest, accountshttp.CodeInvalid},
		{domain.ErrNotFound, http.StatusNotFound, "not_found"},
		{domain.ErrUnauthorized, http.StatusUnauthorized, "unauthorized"},
		{domain.ErrConflict, http.StatusConflict, "conflict"},
		{domain.ErrInvalidGPX, http.StatusBadRequest, "invalid_gpx"},
		{fmt.Errorf("%w: dial tcp: refused", client.ErrUnavailable), http.StatusServiceUnavailable, "oidc_unavailable"},
		{&client.APIError{Status: http.StatusForbidden, Code: "user_banned"}, http.StatusBadGateway, "kipitid_refused"},
		{fmt.Errorf("%w: %w", domain.ErrNotFound, &client.APIError{Status: http.StatusNotFound}), http.StatusNotFound, "not_found"},
		{errors.New("pq: connection refused"), http.StatusInternalServerError, "internal"},
	}
	for _, c := range cases {
		for _, err := range []error{c.err, fmt.Errorf("context: %w", c.err)} {
			rec := httptest.NewRecorder()
			writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err)
			t.Run(err.Error(), func(t *testing.T) { wantError(t, rec, c.status, c.code) })
		}
	}

	rec := httptest.NewRecorder()
	writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("pq: password=hunter2"))
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("internal error leaks its message: %s", rec.Body)
	}

	rec = httptest.NewRecorder()
	writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), accounts.Banned("spam"))
	if e := wantError(t, rec, http.StatusForbidden, "banned"); e.Params["reason"] != "spam" {
		t.Errorf("ban reason %v, want spam", e.Params)
	}
}

func TestDecodeJSONRejectsBadBodies(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":     `{"ids":`,
		"unknown field": `{"ids":[],"all":true}`,
		"too large":     `{"ids":["` + strings.Repeat("a", 1<<20) + `"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := NewHikeHandler(newReadService(), nil, nil, 1)
			rec := call(h.DeleteMany, http.MethodPost, "/", "/", jsonBody(body), userOf(uuid.New()))
			wantError(t, rec, http.StatusBadRequest, "invalid_body")
		})
	}
}

func TestInvalidIDIsNotFound(t *testing.T) {
	rec := call(NewSummitHandler(nil).OnHike, http.MethodGet, "/hikes/{id}", "/hikes/nope", nil, nil)
	wantError(t, rec, http.StatusNotFound, "not_found")
}

func TestGPXFilename(t *testing.T) {
	for in, want := range map[string]string{
		"Lac Blanc":        "Lac Blanc.gpx",
		`a/b\c:d*e?"<>|`:   "a_b_c_d_e_____.gpx",
		"  ":               "hike.gpx",
		"tab\there":        "tab_here.gpx",
		"../../etc/passwd": ".._.._etc_passwd.gpx",
	} {
		if got := gpxFilename(in); got != want {
			t.Errorf("gpxFilename(%q) = %q, want %q", in, got, want)
		}
	}
}
