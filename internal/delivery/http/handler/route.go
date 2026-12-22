package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

// A point placed asks for one leg, one moved for two.
const (
	maxLegs    = 120
	legsWindow = time.Minute
)

// Planner draws planned routes along paths.
type Planner interface {
	Leg(ctx context.Context, from, to domain.Point) (*hike.RouteLeg, error)
}

type RouteHandler struct {
	svc     Planner
	limiter accountshttp.Limiter
}

func NewRouteHandler(svc Planner) *RouteHandler {
	return &RouteHandler{svc: svc, limiter: accountshttp.NewLimiter(maxLegs, legsWindow)}
}

// Preview returns the way between two points of a route being drawn; nothing is saved. The router works for each, so
// a network may only ask so often.
func (h *RouteHandler) Preview(w http.ResponseWriter, r *http.Request) {
	if !h.limiter.Allow(r) {
		writeJSON(w, http.StatusTooManyRequests, dto.Error{Error: "too many requests", Code: "rate_limited", Params: map[string]any{"minutes": int(legsWindow.Minutes())}})
		return
	}
	h.limiter.Fail(r)
	var in dto.RoutePreview
	if !decodeJSON(w, r, &in) {
		return
	}
	leg, err := h.svc.Leg(r.Context(), domain.Point{Lon: in.From[0], Lat: in.From[1]}, domain.Point{Lon: in.To[0], Lat: in.To[1]})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.NewRouteLeg(leg))
}
