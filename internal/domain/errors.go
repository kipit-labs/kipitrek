package domain

import (
	"errors"

	"github.com/kipit-labs/kipitid/social"
)

var (
	// ErrNotFound, ErrUnauthorized and ErrConflict are the social module's, so
	// its rules and kipitrek's answer them the same way.
	ErrNotFound     = social.ErrNotFound
	ErrInvalidGPX   = errors.New("invalid gpx file")
	ErrUnauthorized = social.ErrUnauthorized
	ErrConflict     = social.ErrConflict
)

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
