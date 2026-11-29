package auth

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// logs captures what the service logs, as JSON records.
type logs struct{ buf bytes.Buffer }

func captureLogs(t *testing.T) *logs {
	t.Helper()
	l := &logs{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&l.buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return l
}

// record is the last record logged with msg, nil if none.
func (l *logs) record(msg string) map[string]any {
	var found map[string]any
	for sc := bufio.NewScanner(bytes.NewReader(l.buf.Bytes())); sc.Scan(); {
		var r map[string]any
		if json.Unmarshal(sc.Bytes(), &r) == nil && r["msg"] == msg {
			found = r
		}
	}
	return found
}

var fromIP = domain.WithClient(context.Background(), domain.Client{IP: "203.0.113.7"})

// kipitid doesn't verify emails, so a sign-in there can probe which emails have an account here, or take one before
// its owner: each such sign-in is logged with the account and the address it came from, and never a token.
func TestOIDCSignInLogs(t *testing.T) {
	e := newOIDCEnv(t, false)
	l := captureLogs(t)
	local := e.registerVerified(t, "ana@example.com", "password123")
	if _, _, err := e.svc.SignInOIDC(fromIP, ana); err == nil {
		t.Fatal("signed in")
	}
	if _, sess, err := e.svc.SignInOIDC(fromIP, Identity{Subject: "sub-bo", Email: "bo@example.com", IDToken: "secret-id-token"}); err != nil {
		t.Fatal(err)
	} else if r := l.record("account created by the sign-in provider"); r == nil || r["user"] != sess.UserID.String() ||
		r["subject"] != "sub-bo" || r["ip"] != "203.0.113.7" {
		t.Errorf("created: %v", r)
	}
	if r := l.record("sign-in provider sign-in needs a link"); r == nil || r["user"] != local.ID.String() || r["subject"] != ana.Subject ||
		r["ip"] != "203.0.113.7" {
		t.Errorf("link required: %v", r)
	}
	if _, _, err := e.svc.SignInOIDC(fromIP, Identity{Subject: "sub-eve", Email: "bo@example.com"}); err == nil {
		t.Fatal("signed in")
	}
	if r := l.record("sign-in provider sign-in refused: email taken"); r == nil || r["subject"] != "sub-eve" || r["ip"] != "203.0.113.7" {
		t.Errorf("email taken: %v", r)
	}
	if strings.Contains(l.buf.String(), "secret-id-token") || strings.Contains(l.buf.String(), "password123") {
		t.Errorf("a secret logged: %s", l.buf.String())
	}
}

// Admin rights the provider's groups give or take, and wrong passwords at the link step, are logged with the account
// and the address.
func TestOIDCSecurityLogs(t *testing.T) {
	e := newOIDCEnv(t, false)
	l := captureLogs(t)
	e.registerVerified(t, "ana@example.com", "password123")
	if _, _, err := e.svc.LinkOIDC(fromIP, ana, "not my password"); err == nil {
		t.Fatal("linked")
	}
	u, _ := e.users.GetByEmail(context.Background(), "ana@example.com")
	if r := l.record("wrong password to link an account"); r == nil || r["user"] != u.ID.String() || r["ip"] != "203.0.113.7" {
		t.Errorf("wrong link password: %v", r)
	}
	admin := ana
	admin.Admin = true
	if _, _, err := e.svc.LinkOIDC(fromIP, admin, "password123"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.SignInOIDC(fromIP, ana); err != nil {
		t.Fatal(err)
	}
	if r := l.record("admin set by the sign-in provider's groups"); r == nil || r["user"] != u.ID.String() || r["admin"] != false ||
		r["ip"] != "203.0.113.7" {
		t.Errorf("admin change: %v", r)
	}
	if strings.Contains(l.buf.String(), "not my password") || strings.Contains(l.buf.String(), ana.IDToken) {
		t.Errorf("a secret logged: %s", l.buf.String())
	}
}
