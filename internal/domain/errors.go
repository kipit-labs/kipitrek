package domain

import (
	"errors"

	"github.com/kipit-labs/kipitid/social"
)

var (
	// ErrNotFound, ErrUnauthorized and ErrConflict are the social module's, so
	// its rules and kipitrek's answer them the same way.
	ErrNotFound     = social.ErrNotFound
	ErrInvalidGPX   = errors.New("invalid gpx or fit file")
	ErrUnauthorized = social.ErrUnauthorized
	ErrConflict     = social.ErrConflict
	// ErrNoRoute is no path leading from one place to another, ErrRouterUnavailable a router that can't tell.
	ErrNoRoute           = errors.New("no path between these points")
	ErrRouterUnavailable = errors.New("the router can't be reached")
)

// DuplicateError refuses to import a hike the user has already: Hike, theirs or one they are tagged on.
type DuplicateError struct{ Hike *Hike }

func (e *DuplicateError) Error() string { return "already imported as " + e.Hike.Name }

// ValidationError reports invalid user input. Code names the problem for
// clients that show it in the user's language, with Params filling it in.
type ValidationError struct {
	Field   string
	Message string
	Code    string
	Params  map[string]any
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}
