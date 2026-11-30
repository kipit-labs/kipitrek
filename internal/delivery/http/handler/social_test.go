package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

// newSocial serves the shared social routes on an in-memory store, with one
// public hike whose owner is in it.
func newSocial(t *testing.T) (h *SocialHandler, hikeID string) {
	t.Helper()
	h, hikeID, _ = newSocialWith(t, nil)
	return h, hikeID
}

// newSocialWith is newSocial with the store, and users for the user card.
func newSocialWith(t *testing.T, users Users) (h *SocialHandler, hikeID string, fake *socialtest.Fake) {
	t.Helper()
	fake = socialtest.NewFake()
	owner := fake.AddPerson("Ana", social.VisibilityPublic)
	svc := social.NewService(fake, time.Now)
	hikeID = uuid.NewString()
	item := func(_ context.Context, _ uuid.UUID, id string) (social.Item, error) {
		if id != hikeID {
			return social.Item{}, domain.ErrNotFound
		}
		return social.Item{ID: id, OwnerID: owner}, nil
	}
	return NewSocialHandler(svc, social.NewInteractions(svc, fake), item, users), hikeID, fake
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

type users map[uuid.UUID]*domain.User

func (u users) Get(_ context.Context, id uuid.UUID) (*domain.User, error) {
	if v, ok := u[id]; ok {
		return v, nil
	}
	return nil, domain.ErrNotFound
}

// The user card is found like the shared profile: by anyone signed in,
// signed out only when their hikes show.
func TestUserCard(t *testing.T) {
	since := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	bo := &domain.User{ID: uuid.New(), Name: "Bo", Email: "bo@test.local", CreatedAt: since}
	h, _, fake := newSocialWith(t, users{bo.ID: bo})
	fake.AddPersonWithID(bo.ID.String(), "Bo", social.VisibilityFriends)
	me := &domain.User{ID: uuid.New()}
	target := "/users/" + bo.ID.String()

	rec := call(h.User, http.MethodGet, "/users/{id}", target, nil, me)
	var card dto.PublicUser
	if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if card.ID != bo.ID.String() || !card.CreatedAt.Equal(since) || strings.Contains(rec.Body.String(), "bo@test.local") {
		t.Errorf("card %s", rec.Body)
	}
	wantError(t, call(h.User, http.MethodGet, "/users/{id}", target, nil, nil), http.StatusNotFound, "not_found")
	fake.SetVisibility(bo.ID.String(), social.VisibilityPublic)
	if rec := call(h.User, http.MethodGet, "/users/{id}", target, nil, nil); rec.Code != http.StatusOK {
		t.Errorf("public, signed out: status %d", rec.Code)
	}
	wantError(t, call(h.User, http.MethodGet, "/users/{id}", "/users/nope", nil, me), http.StatusNotFound, "not_found")
}
