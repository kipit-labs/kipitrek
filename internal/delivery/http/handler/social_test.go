package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// newSocial serves the shared social routes on an in-memory store, with one
// public hike whose owner is in it.
func newSocial(t *testing.T) (h *SocialHandler, hikeID string) {
	t.Helper()
	fake := socialtest.NewFake()
	owner := fake.AddPerson("Ana", social.VisibilityPublic)
	svc := social.NewService(fake, time.Now)
	hikeID = uuid.NewString()
	item := func(_ context.Context, id string) (social.Item, error) {
		if id != hikeID {
			return social.Item{}, domain.ErrNotFound
		}
		return social.Item{ID: id, OwnerID: owner}, nil
	}
	return NewSocialHandler(svc, social.NewInteractions(svc, fake), item, nil), hikeID
}

// The shared routes answer with kipitrek's error JSON, codes and statuses.
func TestSocialErrors(t *testing.T) {
	h, hikeID := newSocial(t)
	me := &domain.User{ID: uuid.New()}
	comments := "/api/hikes/" + hikeID + "/comments"

	rec := call(h.ServeHTTP, http.MethodPut, "/api/social/friends/{id}", "/api/social/friends/"+me.ID.String(), nil, me)
	if e := wantError(t, rec, http.StatusBadRequest, "self_friend"); e.Field != "user" {
		t.Errorf("field %q", e.Field)
	}
	rec = call(h.ServeHTTP, http.MethodPut, "/api/social/friends/{id}", "/api/social/friends/nope", nil, me)
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = call(h.ServeHTTP, http.MethodDelete, "/api/social/friends/{id}", "/api/social/friends/"+uuid.NewString(), nil, me)
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = call(h.ServeHTTP, http.MethodGet, "/api/social/connections", "/api/social/connections", nil, nil)
	wantError(t, rec, http.StatusUnauthorized, "unauthorized")

	rec = call(h.ServeHTTP, http.MethodPost, "/api/hikes/{id}/comments", comments, jsonBody(`{"body":"  "}`), me)
	wantError(t, rec, http.StatusBadRequest, "comment_empty")
	rec = call(h.ServeHTTP, http.MethodPost, "/api/hikes/{id}/comments", comments,
		jsonBody(`{"body":"`+strings.Repeat("a", social.MaxComment+1)+`"}`), me)
	if e := wantError(t, rec, http.StatusBadRequest, "comment_too_long"); e.Params["max"] != float64(social.MaxComment) {
		t.Errorf("params %v", e.Params)
	}
	rec = call(h.ServeHTTP, http.MethodPost, "/api/hikes/{id}/comments", comments, jsonBody(`{"text":"hi"}`), me)
	wantError(t, rec, http.StatusBadRequest, "invalid_body")
	rec = call(h.ServeHTTP, http.MethodDelete, "/api/hikes/{id}/comments/{commentId}", comments+"/"+uuid.NewString(), nil, me)
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = call(h.ServeHTTP, http.MethodPut, "/api/hikes/{id}/kudos", "/api/hikes/"+uuid.NewString()+"/kudos", nil, me)
	wantError(t, rec, http.StatusNotFound, "not_found")
}

// Kudos and comments mount under kipitrek's hike route.
func TestSocialCommentOnAHike(t *testing.T) {
	h, hikeID := newSocial(t)
	me := &domain.User{ID: uuid.New()}
	rec := call(h.ServeHTTP, http.MethodPost, "/api/hikes/{id}/comments", "/api/hikes/"+hikeID+"/comments", jsonBody(`{"body":" nice "}`), me)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"body":"nice"`) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}
