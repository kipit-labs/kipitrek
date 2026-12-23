package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/smtp"

	"github.com/kipit-labs/kipitrek/internal/config"
)

// openMailer is the mail server's mailer, nil with none set.
func openMailer(c *config.SMTP) (accounts.Mailer, error) {
	if c == nil {
		return nil, nil
	}
	m, err := smtp.New(smtp.Config{Host: c.Host, Port: c.Port, Username: c.Username, Password: c.Password, From: c.From,
		Security: smtp.Auto, Insecure: c.Insecure})
	if err != nil {
		return nil, err
	}
	return namingSetting{m}, nil
}

// namingSetting adds SMTP_INSECURE to the error of an email refused for want of STARTTLS, which the accounts module logs.
type namingSetting struct{ accounts.Mailer }

func (m namingSetting) Send(ctx context.Context, to, subject, text string) error {
	err := m.Mailer.Send(ctx, to, subject, text)
	// The module has no error value for it, only this text.
	if err != nil && strings.Contains(err.Error(), "refusing to send in clear text") {
		return fmt.Errorf("%w; SMTP_INSECURE=true sends it anyway", err)
	}
	return err
}
