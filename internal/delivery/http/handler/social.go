package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/delivery/http/middleware"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

// Users finds the account behind a profile, for what kipitrek shows on top
// of the shared one.
type Users interface {
	Get(ctx context.Context, id string) (domain.User, error)
}

// SocialHandler serves the social routes every kipit-labs app shares
// (kipitid/social/socialhttp: friends, profiles, kudos and comments on
// hikes) with kipitrek's sessions and error JSON, and User, kipitrek's own
// part of a profile.
type SocialHandler struct {
	mux   *http.ServeMux
	svc   socialhttp.Service
	users Users
}

// HikeItemPattern is where kudos and comments on a hike are served.
const HikeItemPattern = "/api/hikes/{id}"

// HikeItem resolves /api/hikes/{id} for kudos and comments: not found unless
// viewer may see the hike.
type HikeItem func(ctx context.Context, viewer uuid.UUID, id string) (social.Item, error)

// Picture is a person's picture of that version, a JPEG; not found for any
// other than theirs.
type Picture func(ctx context.Context, userID, version string) ([]byte, error)

// NewSocialHandler mounts the shared routes. svc is the social.Service, or
// kipitid's client.Friends when connected; picture reads from kipitid, nil
// without one: nobody has a picture then.
func NewSocialHandler(svc socialhttp.Service, picture Picture, in *social.Interactions, hike HikeItem, users Users) *SocialHandler {
	o := socialhttp.Options{
		CurrentUser: func(r *http.Request) (string, bool) {
			u := middleware.UserFrom(r.Context())
			if u == nil {
				return "", false
			}
			return u.ID, true
		},
		WriteError: writeError,
		Picture:    picture,
	}
	mux := http.NewServeMux()
	socialhttp.Mount(mux, svc, o)
	socialhttp.MountItems(mux, HikeItemPattern, in, func(ctx context.Context, id string) (social.Item, error) {
		return hike(ctx, middleware.ViewerID(ctx), id)
	}, o)
	return &SocialHandler{mux: mux, svc: svc, users: users}
}

// ServeHTTP answers the shared routes; the router mounts each one behind
// kipitrek's session middleware.
func (h *SocialHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// User is the user card with since when they hike here, which the shared
// profile lacks; found for whoever finds their profile.
func (h *SocialHandler) User(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := h.svc.Profile(r.Context(), socialID(middleware.ViewerID(r.Context())), id); err != nil {
		writeError(w, r, err)
		return
	}
	u, err := h.users.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.NewPublicUser(&u))
}

// socialID is a user id as the social rules take it: "" for uuid.Nil, the
// anonymous visitor.
func socialID(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}
