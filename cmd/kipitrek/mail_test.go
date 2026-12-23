package main

import (
	"context"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/smtp/smtptest"

	"github.com/kipit-labs/kipitrek/internal/config"
)

// A server without STARTTLS gets email only on this machine or with SMTP_INSECURE; refused, the error names the setting.
func TestMailInClearText(t *testing.T) {
	const elsewhere = "0.0.0.0" // not a loopback address, so another host to the mailer; dialing it reaches this machine
	for name, c := range map[string]struct {
		host     string
		insecure bool
		sent     bool
	}{
		"another host":                    {elsewhere, false, false},
		"another host with SMTP_INSECURE": {elsewhere, true, true},
		"this machine":                    {"127.0.0.1", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv := smtptest.NewServer(t)
			m, err := openMailer(&config.SMTP{Host: c.host, Port: srv.Port, From: "noreply@kipitrek.test", Insecure: c.insecure})
			if err != nil {
				t.Fatal(err)
			}
			err = m.Send(context.Background(), "alice@example.com", "Hello", "a link")
			if c.sent {
				if err != nil {
					t.Fatal(err)
				}
				<-srv.Messages
				return
			}
			if err == nil || !strings.Contains(err.Error(), "SMTP_INSECURE") {
				t.Errorf("err = %v", err)
			}
			if len(srv.Messages) != 0 {
				t.Error("sent in clear text")
			}
		})
	}
}
