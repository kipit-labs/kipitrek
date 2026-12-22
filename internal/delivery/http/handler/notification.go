package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/delivery/http/middleware"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

// notificationPageSize is how many notifications a page holds.
const notificationPageSize = 20

// Notifications are what others did about the signed-in user's hikes and friendships.
type Notifications interface {
	List(ctx context.Context, userID uuid.UUID, after *domain.NotificationCursor, limit int) ([]domain.Notification, error)
	CountUnread(ctx context.Context, userID uuid.UUID) (int, error)
	MarkRead(ctx context.Context, userID uuid.UUID, id string, until time.Time) error
}

type NotificationHandler struct {
	svc Notifications
}

func NewNotificationHandler(svc Notifications) *NotificationHandler {
	return &NotificationHandler{svc: svc}
}

// List returns a page of notifications, the newest first.
func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	var after *domain.NotificationCursor
	if c := r.URL.Query().Get("cursor"); c != "" {
		cur, err := dto.ParseNotificationCursor(c)
		if err != nil || !storable(cur.ID) {
			writeJSON(w, http.StatusBadRequest, dto.Error{Error: "invalid cursor", Field: "cursor", Code: "invalid_body"})
			return
		}
		after = cur
	}
	ns, err := h.svc.List(r.Context(), middleware.ViewerID(r.Context()), after, notificationPageSize)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.NewNotifications(ns, len(ns) == notificationPageSize))
}

func (h *NotificationHandler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.CountUnread(r.Context(), middleware.ViewerID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.UnreadCount{Count: n})
}

// Read marks one notification read, or all of them.
func (h *NotificationHandler) Read(w http.ResponseWriter, r *http.Request) {
	var in dto.ReadNotifications
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Until.IsZero() || !storable(in.ID) {
		writeJSON(w, http.StatusBadRequest, dto.Error{Error: "until is required", Field: "until", Code: "invalid_body"})
		return
	}
	if err := h.svc.MarkRead(r.Context(), middleware.ViewerID(r.Context()), in.ID, in.Until); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// storable is whether PostgreSQL takes s as text, which has no NUL.
func storable(s string) bool { return !strings.Contains(s, "\x00") }
