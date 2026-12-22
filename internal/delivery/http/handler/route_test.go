package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

type fakePlanner struct{ err error }

func (f fakePlanner) Leg(_ context.Context, from, to domain.Point) (*hike.RouteLeg, error) {
	ele := 1200.0
	return &hike.RouteLeg{Points: []domain.Sample{{Lon: from.Lon, Lat: from.Lat, Ele: &ele}, {Lon: to.Lon, Lat: to.Lat}}, DistanceM: 5}, f.err
}

func TestRoutePreview(t *testing.T) {
	ask := func(h *RouteHandler, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Preview(rec, httptest.NewRequest(http.MethodPost, "/api/routes/preview", strings.NewReader(body)))
		return rec
	}
	const body = `{"from":[6,45],"to":[6.1,45.2]}`
	h := NewRouteHandler(fakePlanner{})
	want := `{"points":[[6,45,1200],[6.1,45.2,null]],"distanceM":5,"elevationGainM":0,"elevationLossM":0,"pace":[]}`
	if rec := ask(h, body); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := ask(h, `{"from":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body: %d", rec.Code)
	}
	for err, want := range map[error]int{domain.ErrNoRoute: http.StatusUnprocessableEntity, domain.ErrRouterUnavailable: http.StatusBadGateway} {
		if rec := ask(NewRouteHandler(fakePlanner{err}), body); rec.Code != want {
			t.Errorf("%v: %d, want %d", err, rec.Code, want)
		}
	}
	for range maxLegs {
		ask(h, body)
	}
	if rec := ask(h, body); rec.Code != http.StatusTooManyRequests {
		t.Errorf("asking on and on: %d", rec.Code)
	}
}
