package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	kipitid "github.com/kipit-labs/kipitid/client"

	"github.com/kipit-labs/kipitrek/internal/usecase/account"
)

// isKipitid asks the provider whether it is kipitid, waiting a minute at most for it to answer: what the app serves
// depends on it.
func isKipitid(ctx context.Context, c *kipitid.Client) (bool, error) {
	for attempt := 1; ; attempt++ {
		on, err := c.IsKipitid(ctx)
		if err == nil || attempt == 12 {
			return on, err
		}
		slog.Warn("sign-in provider not reachable, retrying", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// profiles sends the profile settings to kipitid, through the puller, which pulls them back.
type profiles struct{ p *kipitid.Puller }

func (k profiles) UpdateProfile(ctx context.Context, id uuid.UUID, p account.Profile) error {
	req := kipitid.ProfileRequest{Name: p.Name, Visibility: p.Visibility}
	if p.Language != nil {
		l := string(*p.Language)
		req.Language = &l
	}
	_, err := k.p.UpdateProfile(ctx, id.String(), req)
	return err
}
