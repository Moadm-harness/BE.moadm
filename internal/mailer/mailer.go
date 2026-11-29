package mailer

import (
	"context"
	"log/slog"
)

// Mailer sends magic link mails.
type Mailer interface {
	SendMagicLink(ctx context.Context, to, link string) error
}

// LogMailer writes the magic link to the log instead of sending a mail.
type LogMailer struct {
	logger *slog.Logger
}

// NewLogMailer returns a LogMailer that writes to logger.
func NewLogMailer(logger *slog.Logger) *LogMailer {
	return nil
}

// SendMagicLink writes the link to the log.
func (m *LogMailer) SendMagicLink(ctx context.Context, to, link string) error {
	return nil
}

// SMTPConfig holds the SMTP connection settings.
type SMTPConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	From     string
}

// SMTPMailer sends the magic link through an SMTP server.
type SMTPMailer struct {
	cfg SMTPConfig
}

// NewSMTPMailer returns an SMTPMailer for cfg.
func NewSMTPMailer(cfg SMTPConfig) *SMTPMailer {
	return nil
}

// SendMagicLink sends the link to the address to.
func (m *SMTPMailer) SendMagicLink(ctx context.Context, to, link string) error {
	return nil
}
