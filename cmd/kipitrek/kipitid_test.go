package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kipit-labs/kipitrek/internal/config"
)

// The start waits two minutes for the provider, no more, even when each try hangs; it goes on as soon as it answers.
func TestWaitForIssuer(t *testing.T) {
	down := errors.New("connection refused")
	for name, c := range map[string]struct {
		probe  func(context.Context, time.Duration) (bool, error)
		waited time.Duration
		on     bool
	}{
		"up": {func(context.Context, time.Duration) (bool, error) { return true, nil }, 0, true},
		"up after 90 s": {func(_ context.Context, since time.Duration) (bool, error) {
			if since < 90*time.Second {
				return false, down
			}
			return true, nil
		}, 90 * time.Second, true},
		"down": {func(context.Context, time.Duration) (bool, error) { return false, down }, 2 * time.Minute, false},
		"hanging": {func(ctx context.Context, _ time.Duration) (bool, error) {
			<-ctx.Done()
			return false, down
		}, 2 * time.Minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				on, err := waitForIssuer(t.Context(), func(ctx context.Context) (bool, error) { return c.probe(ctx, time.Since(start)) })
				if on != c.on || (err == nil) != c.on || time.Since(start) != c.waited {
					t.Errorf("%v, %v after %v; want %v after %v", on, err, time.Since(start), c.on, c.waited)
				}
			})
		})
	}
}

func TestRegistrationWarning(t *testing.T) {
	for name, c := range map[string]struct {
		cfg  config.Config
		want string
	}{
		"default":                {config.Config{RegistrationEnabled: true}, ""},
		"open, passwords on":     {config.Config{RegistrationEnabled: true, RegistrationSet: true}, ""},
		"closed, passwords on":   {config.Config{RegistrationSet: true}, "with a password only"},
		"passwords off, not set": {config.Config{RegistrationEnabled: true, LocalLoginOff: true}, ""},
		"passwords off, open":    {config.Config{RegistrationEnabled: true, RegistrationSet: true, LocalLoginOff: true}, "no effect"},
		"passwords off, closed":  {config.Config{RegistrationSet: true, LocalLoginOff: true}, "no effect"},
	} {
		if got := registrationWarning(&c.cfg); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
