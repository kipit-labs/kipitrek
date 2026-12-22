package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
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

// errorBody is what an error answers: its status and its JSON, with a code the web app translates. The accounts
// module's errors carry their own code (accounts.Codes, accountshttp.Codes).
func errorBody(r *http.Request, err error) (int, dto.Error) {
	var ve *domain.ValidationError
	var se *social.Error
	var me *accounts.Error
	var ce *client.Error
	var ae *client.APIError
	switch {
	case errors.As(err, &ve):
		return http.StatusBadRequest, dto.Error{Error: ve.Message, Field: ve.Field, Code: ve.Code, Params: ve.Params}
	case errors.As(err, &se) && errors.Is(se.Kind, social.ErrInvalid):
		return http.StatusBadRequest, dto.Error{Error: se.Msg, Field: se.Field, Code: se.Code, Params: se.Params}
	case errors.As(err, &me):
		return accountsStatus(me.Kind), dto.Error{Error: me.Msg, Code: me.Code, Params: me.Params}
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, accounts.ErrNotFound):
		return http.StatusNotFound, dto.Error{Error: "not found", Code: "not_found"}
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, dto.Error{Error: "unauthorized", Code: "unauthorized"}
	case errors.Is(err, domain.ErrConflict), errors.Is(err, accounts.ErrConflict):
		return http.StatusConflict, dto.Error{Error: "conflict", Code: "conflict"}
	case errors.Is(err, accounts.ErrInvalid):
		return http.StatusBadRequest, dto.Error{Error: err.Error(), Code: accountshttp.CodeInvalid}
	case errors.Is(err, domain.ErrInvalidGPX):
		return http.StatusBadRequest, dto.Error{Error: err.Error(), Code: "invalid_gpx"}
	case errors.Is(err, domain.ErrNoRoute):
		return http.StatusUnprocessableEntity, dto.Error{Error: err.Error(), Code: "no_route"}
	case errors.Is(err, domain.ErrRouterUnavailable):
		return http.StatusBadGateway, dto.Error{Error: err.Error(), Code: "router_unavailable"}
	case errors.As(err, &ce): // kipitid can't be reached
		slog.Warn("kipitid unavailable", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusServiceUnavailable, dto.Error{Error: ce.Msg, Code: ce.Code}
	case errors.As(err, &ae): // kipitid refused what kipitrek's checks let through
		slog.Warn("kipitid refused", "method", r.Method, "path", r.URL.Path, "status", ae.Status, "code", ae.Code, "err", err)
		return http.StatusBadGateway, dto.Error{Error: "kipitid refused the change", Code: "kipitid_refused"}
	case errors.Is(err, context.Canceled):
		// The client went away (a reload, a closed tab): nobody reads the answer.
		return 499, dto.Error{Error: "canceled"}
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusInternalServerError, dto.Error{Error: "internal server error", Code: "internal"}
	}
}

// accountsStatus is the HTTP status of an accounts module error's kind, as accountshttp answers it.
func accountsStatus(kind error) int {
	switch {
	case errors.Is(kind, accounts.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(kind, accounts.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(kind, accounts.ErrConflict):
		return http.StatusConflict
	case errors.Is(kind, accounts.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(kind, accounts.ErrLimited):
		return http.StatusTooManyRequests
	default:
		return http.StatusBadRequest
	}
}

// WriteError answers err with kipitrek's error JSON: the accounts module's routes answer with it too.
func WriteError(w http.ResponseWriter, r *http.Request, err error) { writeError(w, r, err) }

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
