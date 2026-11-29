package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strings"
	"time"
)

const (
	smtpDialTimeout = 5 * time.Second
	smtpSendTimeout = 10 * time.Second
	mailSubject     = "Your Moadm login link"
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
	if logger == nil {
		logger = slog.Default()
	}
	return &LogMailer{logger: logger}
}

// SendMagicLink writes the link to the log.
func (m *LogMailer) SendMagicLink(ctx context.Context, to, link string) error {
	m.logger.InfoContext(ctx, "magic link mail (MAILER=log)", "to", to, "link", link)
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
	return &SMTPMailer{cfg: cfg}
}

// SendMagicLink sends the link to the address to.
func (m *SMTPMailer) SendMagicLink(ctx context.Context, to, link string) error {
	dialer := net.Dialer{Timeout: smtpDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.cfg.Host, m.cfg.Port))
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	deadline := time.Now().Add(smtpSendTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp greeting: %w", err)
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if m.cfg.User != "" {
		if err := client.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(m.cfg.From); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}
	body, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := body.Write([]byte(m.message(to, link))); err != nil {
		_ = body.Close()
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := body.Close(); err != nil {
		return fmt.Errorf("smtp data end: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func (m *SMTPMailer) message(to, link string) string {
	lines := []string{
		"From: " + m.cfg.From,
		"To: " + to,
		"Subject: " + mailSubject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		"Open this link to log in to Moadm. The link expires in 15 minutes and works once.",
		"",
		link,
		"",
		"If you did not ask for this mail, you can ignore it.",
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}
