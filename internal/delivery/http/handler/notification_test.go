package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/delivery/http/dto"
	"github.com/kipit-labs/kipitrek/internal/domain"
)

type fakeNotifications struct {
	list  []domain.Notification
	after *domain.NotificationCursor
	id    string
	until time.Time
}

func (f *fakeNotifications) List(_ context.Context, _ uuid.UUID, after *domain.NotificationCursor, limit int) ([]domain.Notification, error) {
	f.after = after
	return f.list[:min(limit, len(f.list))], nil
}
func (f *fakeNotifications) CountUnread(context.Context, uuid.UUID) (int, error) { return 3, nil }
func (f *fakeNotifications) MarkRead(_ context.Context, _ uuid.UUID, id string, until time.Time) error {
	f.id, f.until = id, until
	return nil
}

func TestNotificationPaging(t *testing.T) {
	at := time.Date(2026, 5, 1, 8, 0, 0, 123456000, time.UTC)
	f := &fakeNotifications{}
	for range notificationPageSize {
		f.list = append(f.list, domain.Notification{ID: "friend_request:x", Type: domain.NotifyFriendRequest, Actors: 1, At: at})
	}
	h := NewNotificationHandler(f)
	get := func(query string) (int, dto.Notifications) {
		rec := httptest.NewRecorder()
		h.List(rec, httptest.NewRequest(http.MethodGet, "/api/notifications"+query, nil))
		var out dto.Notifications
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	_, page := get("")
	if page.Next == nil {
		t.Fatal("a full page has no next")
	}
	f.list = f.list[:1]
	if code, page := get("?cursor=" + url.QueryEscape(*page.Next)); code != http.StatusOK || page.Next != nil {
		t.Errorf("last page: %d, next %v", code, page.Next)
	}
	if f.after == nil || !f.after.At.Equal(at) || f.after.ID != "friend_request:x" {
		t.Errorf("cursor read as %+v", f.after)
	}
	for _, bad := range []string{"x", "x_y", "2026-05-01T08:00:00Z_%00"} {
		if code, _ := get("?cursor=" + bad); code != http.StatusBadRequest {
			t.Errorf("cursor %q: %d, want 400", bad, code)
		}
	}
}

func TestReadNotifications(t *testing.T) {
	f := &fakeNotifications{}
	h := NewNotificationHandler(f)
	for body, want := range map[string]int{
		`{"id":"kudos:x","until":"2026-05-01T08:00:00.123456Z"}`: http.StatusNoContent,
		`{"id":"kudos:x"}`: http.StatusBadRequest,
		`{"id":"\u0000","until":"2026-05-01T08:00:00Z"}`: http.StatusBadRequest,
	} {
		rec := httptest.NewRecorder()
		h.Read(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/read", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	if f.id != "kudos:x" || f.until.Nanosecond() != 123456000 {
		t.Errorf("marked %q until %v", f.id, f.until)
	}
}
