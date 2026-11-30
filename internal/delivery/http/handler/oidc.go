package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/kipit-labs/kipitid/client"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/auth"
)

type OIDCService interface {
	SignInOIDC(ctx context.Context, id auth.Identity) (string, *domain.Session, error)
	LinkOIDC(ctx context.Context, id auth.Identity, password string) (string, *domain.Session, error)
}

// OIDCHandler signs people in at the OpenID Connect provider (kipitid), through the client module, and links the
// accounts they had here.
type OIDCHandler struct {
	svc  OIDCService
	auth *AuthHandler
	c    *client.Client
}

// NewOIDCHandler serves sign-in at the provider of cfg; signing out of authH then signs out there too.
func NewOIDCHandler(svc OIDCService, authH *AuthHandler, cfg client.Config) *OIDCHandler {
	h := &OIDCHandler{svc: svc, auth: authH}
	h.c = client.New(cfg, oidcApp{h})
	authH.signOutURL = h.c.SignOutURL
	return h
}

// Client is the client module's, which also syncs with kipitid.
func (h *OIDCHandler) Client() *client.Client { return h.c }

// Start sends the browser to the provider (?next=, ?prompt=login).
func (h *OIDCHandler) Start(w http.ResponseWriter, r *http.Request) { h.c.Start(w, r) }

// Callback is where the provider sends the browser back.
func (h *OIDCHandler) Callback(w http.ResponseWriter, r *http.Request) { h.c.Callback(w, r) }

// PendingLink answers which account the browser's waiting sign-in would link to.
func (h *OIDCHandler) PendingLink(w http.ResponseWriter, r *http.Request) {
	id, ok := h.c.PendingLink(r)
	if !ok {
		writeError(w, r, domain.ErrLinkExpired)
		return
	}
	writeJSON(w, http.StatusOK, dto.PendingLink{Email: id.Email})
}

// Link links the browser's waiting sign-in to the account made here with its email, given that account's password,
// and signs in. A wrong password leaves it waiting for another try; a link happens once.
func (h *OIDCHandler) Link(w http.ResponseWriter, r *http.Request) {
	var in dto.LinkAccount
	if !decodeJSON(w, r, &in) {
		return
	}
	id, release, ok := h.c.ClaimLink(r)
	if !ok {
		writeError(w, r, domain.ErrLinkExpired)
		return
	}
	token, sess, err := h.svc.LinkOIDC(r.Context(), identity(id), in.Password)
	release(err == nil || errors.Is(err, domain.ErrLinkExpired))
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.c.DropLink(w, r)
	h.auth.setCookie(w, token, sess.ExpiresAt)
	w.WriteHeader(http.StatusNoContent)
}

// CancelLink drops the browser's waiting sign-in: the person chose not to link.
func (h *OIDCHandler) CancelLink(w http.ResponseWriter, r *http.Request) {
	h.c.DropLink(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// LinkKey is the account the browser's waiting sign-in would link to, "" for none: the sign-in limiter's key.
func (h *OIDCHandler) LinkKey(r *http.Request) string {
	id, _ := h.c.PendingLink(r)
	return strings.ToLower(strings.TrimSpace(id.Email))
}

func identity(id client.Identity) auth.Identity {
	return auth.Identity{Subject: id.Subject, Email: id.Email, Name: id.Name, Admin: id.Admin, IDToken: id.IDToken, AuthTime: id.AuthTime,
		SID: id.SID}
}

// oidcApp is the handler as the client module's App.
type oidcApp struct{ h *OIDCHandler }

func (a oidcApp) SignIn(w http.ResponseWriter, r *http.Request, id client.Identity) error {
	token, sess, err := a.h.svc.SignInOIDC(r.Context(), identity(id))
	if errors.Is(err, domain.ErrLinkRequired) {
		a.h.c.HoldLink(w, r, id)
	}
	if err != nil {
		return err
	}
	a.h.auth.setCookie(w, token, sess.ExpiresAt)
	return nil
}

// Failed sends the browser to the link step, or back to the sign-in page, which shows what went wrong
// (?error=<code>).
func (a oidcApp) Failed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, domain.ErrLinkRequired) {
		http.Redirect(w, r, "/link-account", http.StatusFound)
		return
	}
	var ce *client.Error
	code := ""
	if errors.As(err, &ce) {
		code = ce.Code
		slog.Info("OpenID Connect sign-in failed", "err", err)
	} else {
		_, body := errorBody(r, err)
		code = body.Code
	}
	http.Redirect(w, r, "/login?"+url.Values{"error": {code}}.Encode(), http.StatusFound)
}
