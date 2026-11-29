package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode response", "err", err)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, body := errorBody(r, err)
	writeJSON(w, status, body)
}

// errorBody is what an error answers: its status and its JSON, with a code the web app translates.
func errorBody(r *http.Request, err error) (int, dto.Error) {
	var ve *domain.ValidationError
	var se *social.Error
	var be *domain.BannedError
	var ce *client.Error
	var ae *client.APIError
	switch {
	case errors.As(err, &ve):
		return http.StatusBadRequest, dto.Error{Error: ve.Message, Field: ve.Field, Code: ve.Code, Params: ve.Params}
	case errors.As(err, &se) && errors.Is(se.Kind, social.ErrInvalid):
		return http.StatusBadRequest, dto.Error{Error: se.Msg, Field: se.Field, Code: se.Code, Params: se.Params}
	case errors.As(err, &be):
		return http.StatusForbidden, dto.Error{Error: "your account was suspended: " + be.Reason, Code: "banned", Reason: be.Reason}
	case errors.Is(err, domain.ErrEmailDisabled):
		return http.StatusServiceUnavailable, dto.Error{Error: "email is not set up here; ask an admin for a password link", Code: "email_disabled"}
	case errors.Is(err, domain.ErrRegistrationClosed):
		return http.StatusForbidden, dto.Error{Error: "sign-up is closed; ask the admin for an invite", Code: "registration_closed"}
	case errors.Is(err, domain.ErrLocalLoginOff):
		return http.StatusForbidden, dto.Error{Error: "password sign-in is off here; use the sign-in button", Code: "local_login_off"}
	case errors.Is(err, domain.ErrLinkRequired):
		return http.StatusConflict, dto.Error{Error: "link the account with this email first", Code: "link_required"}
	case errors.Is(err, domain.ErrLinkExpired):
		return http.StatusGone, dto.Error{Error: "this sign-in expired; start again", Code: "link_expired"}
	case errors.Is(err, domain.ErrOIDCEmailTaken):
		return http.StatusConflict, dto.Error{Error: "an account with this email already exists here", Code: "oidc_email_taken"}
	case errors.Is(err, domain.ErrOIDCAccount):
		return http.StatusBadRequest, dto.Error{Error: "the sign-in provider sent no valid email address", Code: "oidc_account_invalid"}
	case errors.Is(err, domain.ErrReauthRequired):
		return http.StatusForbidden, dto.Error{Error: "sign in again first", Code: "reauth_required"}
	case errors.Is(err, domain.ErrAtProvider):
		return http.StatusForbidden, dto.Error{Error: "this account's password is at the sign-in provider", Code: "at_provider"}
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, dto.Error{Error: "not found", Code: "not_found"}
	case errors.Is(err, domain.ErrInvalidCredentials):
		return http.StatusUnauthorized, dto.Error{Error: "invalid email or password", Code: "invalid_credentials"}
	case errors.Is(err, domain.ErrEmailNotVerified):
		return http.StatusForbidden, dto.Error{Error: "email not verified", Field: "email", Code: "email_not_verified"}
	case errors.Is(err, domain.ErrInvalidToken):
		return http.StatusBadRequest, dto.Error{Error: "this link is invalid or has expired", Code: "invalid_token"}
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, dto.Error{Error: "unauthorized", Code: "unauthorized"}
	case errors.Is(err, domain.ErrEmailTaken):
		return http.StatusConflict, dto.Error{Error: "email already registered", Field: "email", Code: "email_taken"}
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, dto.Error{Error: "conflict", Code: "conflict"}
	case errors.Is(err, domain.ErrInvalidGPX):
		return http.StatusBadRequest, dto.Error{Error: err.Error(), Code: "invalid_gpx"}
	case errors.As(err, &ce): // kipitid can't be reached
		slog.Warn("kipitid unavailable", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusServiceUnavailable, dto.Error{Error: ce.Msg, Code: ce.Code}
	case errors.As(err, &ae): // kipitid refused what kipitrek's checks let through
		slog.Warn("kipitid refused", "method", r.Method, "path", r.URL.Path, "status", ae.Status, "code", ae.Code, "err", err)
		return http.StatusBadGateway, dto.Error{Error: "kipitid refused the change", Code: "kipitid_refused"}
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusInternalServerError, dto.Error{Error: "internal server error", Code: "internal"}
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, dto.Error{Error: "invalid request body", Code: "invalid_body"})
		return false
	}
	return true
}
