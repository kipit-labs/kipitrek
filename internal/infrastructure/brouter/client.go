// Package brouter finds walking routes with a BRouter server (https://github.com/abrensch/brouter).
package brouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// maxAnswer bounds what is read of an answer, far over a route's size.
const maxAnswer = 16 << 20

type Client struct {
	url, profile string
	http         *http.Client
}

// NewClient routes with the server at endpoint (its /brouter), by one of its profiles.
func NewClient(endpoint, profile string) *Client {
	return &Client{url: endpoint, profile: profile, http: &http.Client{Timeout: 15 * time.Second}}
}

// Route asks for the way from one place to another, with its elevation.
func (c *Client) Route(ctx context.Context, from, to domain.Point) ([]domain.Sample, error) {
	v := url.Values{
		"lonlats":        {fmt.Sprintf("%.6f,%.6f|%.6f,%.6f", from.Lon, from.Lat, to.Lon, to.Lat)},
		"profile":        {c.profile},
		"alternativeidx": {"0"},
		"format":         {"geojson"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err // without the URL, which says where someone plans to hike
		}
		slog.Warn("router unreachable", "err", err)
		return nil, domain.ErrRouterUnavailable
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		slog.Warn("router", "err", err)
		return nil, domain.ErrRouterUnavailable
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		// No path near a point or between them, or no map data there: it says which in plain text.
		slog.Info("router found no route", "answer", string(body[:min(len(body), 200)]))
		return nil, domain.ErrNoRoute
	default:
		slog.Warn("router", "status", res.Status)
		return nil, domain.ErrRouterUnavailable
	}
	var out struct {
		Features []struct {
			Geometry struct {
				Coordinates [][]float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		slog.Warn("router answered no GeoJSON", "err", err)
		return nil, domain.ErrRouterUnavailable
	}
	if len(out.Features) == 0 || len(out.Features[0].Geometry.Coordinates) < 2 {
		return nil, domain.ErrNoRoute
	}
	samples := make([]domain.Sample, 0, len(out.Features[0].Geometry.Coordinates))
	for _, p := range out.Features[0].Geometry.Coordinates {
		if len(p) < 2 {
			return nil, domain.ErrRouterUnavailable
		}
		s := domain.Sample{Lon: p[0], Lat: p[1]}
		if len(p) > 2 {
			s.Ele = &p[2]
		}
		samples = append(samples, s)
	}
	return samples, nil
}
