package brouter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

var from, to = domain.Point{Lon: 6.1234567, Lat: 45.5}, domain.Point{Lon: 6.2, Lat: 45.6}

func ask(t *testing.T, status int, body string) ([]domain.Sample, *http.Request, error) {
	t.Helper()
	var asked *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL+"/brouter", "hiking-mountain").Route(context.Background(), from, to)
	return got, asked, err
}

func TestRoute(t *testing.T) {
	got, r, err := ask(t, http.StatusOK, `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"track-length":"3000"},
		"geometry":{"type":"LineString","coordinates":[[6.123,45.5,1200.5],[6.15,45.55],[6.2,45.6,1300]]}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	q := r.URL.Query()
	if r.URL.Path != "/brouter" || q.Get("lonlats") != "6.123457,45.500000|6.200000,45.600000" || q.Get("profile") != "hiking-mountain" ||
		q.Get("format") != "geojson" || q.Get("alternativeidx") != "0" {
		t.Errorf("asked %s", r.URL)
	}
	if len(got) != 3 || got[0].Lon != 6.123 || got[0].Lat != 45.5 || got[0].Ele == nil || *got[0].Ele != 1200.5 || got[1].Ele != nil {
		t.Errorf("got %+v", got)
	}
}

func TestRouteErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"no path", http.StatusBadRequest, "target island detected for section 0\n", domain.ErrNoRoute},
		{"no line", http.StatusOK, `{"features":[]}`, domain.ErrNoRoute},
		{"broken", http.StatusInternalServerError, "", domain.ErrRouterUnavailable},
		{"not a router", http.StatusOK, "<html>", domain.ErrRouterUnavailable},
		{"a point without a place", http.StatusOK, `{"features":[{"geometry":{"coordinates":[[6,45],[6]]}}]}`, domain.ErrRouterUnavailable},
	} {
		if _, _, err := ask(t, tc.status, tc.body); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	if _, err := NewClient("http://127.0.0.1:1/brouter", "x").Route(context.Background(), from, to); !errors.Is(err, domain.ErrRouterUnavailable) {
		t.Errorf("nobody there: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewClient("http://127.0.0.1:1/brouter", "x").Route(ctx, from, to); !errors.Is(err, context.Canceled) {
		t.Errorf("the client went away: %v", err)
	}
}
