package domain

import (
	"errors"

	"github.com/kipit-labs/kipitid/social"
)

var (
	// ErrNotFound, ErrUnauthorized and ErrConflict are the social module's, so
	// its rules and kipitrek's answer them the same way.
	ErrNotFound           = social.ErrNotFound
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidGPX         = errors.New("invalid gpx file")
	ErrUnauthorized       = social.ErrUnauthorized
	ErrConflict           = social.ErrConflict
	ErrEmailNotVerified   = errors.New("email not verified")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrRegistrationClosed = errors.New("registration closed")
	// ErrEmailDisabled means no mail server is configured.
	ErrEmailDisabled = errors.New("email is not configured")
	// ErrLocalLoginOff refuses passwords when LOCAL_LOGIN=false: the provider is the only way in.
	ErrLocalLoginOff = errors.New("password sign-in is off")
	// ErrLinkRequired: the provider's sign-in has the email of an account made here, which the person must prove is
	// theirs before the two are linked. The provider doesn't verify emails, so the email alone proves nothing.
	ErrLinkRequired = errors.New("link the existing account first")
	// ErrLinkExpired: there is no sign-in waiting to be linked in this browser (it expired, or was used).
	ErrLinkExpired = errors.New("this sign-in expired")
	// ErrOIDCEmailTaken: the email is another provider account's here.
	ErrOIDCEmailTaken = errors.New("an account with this email already exists")
	// ErrOIDCAccount is the provider's sign-in, without an email or subject the app can use.
	ErrOIDCAccount = errors.New("the sign-in provider sent no usable account")
	// ErrReauthRequired asks an account without a password here to sign in again at the provider first.
	ErrReauthRequired = errors.New("sign in again first")
	// ErrAtProvider: the account's password is at the provider, not here.
	ErrAtProvider = errors.New("this account signs in with the provider")
)

// BannedError refuses to sign in a user an admin banned.
type BannedError struct {
	Reason string
}

func (e *BannedError) Error() string {
	return "account banned: " + e.Reason
}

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
