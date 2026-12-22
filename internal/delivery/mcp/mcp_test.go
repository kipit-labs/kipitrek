package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// An agent reads what it can act on; what failed inside is logged, and never told.
func TestExplain(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tt := range map[string]struct {
		ctx    context.Context
		err    error
		want   string
		logged bool
	}{
		"an input":        {err: inputError("year must be four digits"), want: "year must be four digits"},
		"a refused value": {err: fmt.Errorf("update: %w", &domain.ValidationError{Field: "name", Message: "must not be empty"}), want: "name: must not be empty"},
		"another's hike":  {err: domain.ErrNotFound, want: "no such hike of theirs: list_hikes has the ids"},
		"the agent left":  {ctx: gone, err: errors.New("interrupted"), want: context.Canceled.Error()},
		"a failure":       {err: errors.New("dial db.internal"), want: "kipitrek failed: try again later", logged: true},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			got := (&tools{log: slog.New(slog.NewTextHandler(&log, nil))}).explain(ctx, "get_hike", tt.err)
			if got.Error() != tt.want || strings.Contains(log.String(), tt.err.Error()) != tt.logged {
				t.Errorf("told %q, logged %q", got, log.String())
			}
		})
	}
}
