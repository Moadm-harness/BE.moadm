package app

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
)

const (
	envFEBaseURL    = "MOADM_FE_BASE_URL"
	envMailDriver   = "MOADM_MAIL_DRIVER"
	envResendAPIKey = "MOADM_RESEND_API_KEY"
	envResendFrom   = "MOADM_RESEND_FROM"

	MailDriverResend = "resend"
	MailDriverLog    = "log"
)

func loadMail(get func(string) string, cfg *Config) []error {
	var problems []error

	cfg.FEBaseURL = get(envFEBaseURL)
	if cfg.FEBaseURL == "" {
		problems = append(problems, fmt.Errorf("%s is required", envFEBaseURL))
	} else if err := checkHTTPURL(envFEBaseURL, cfg.FEBaseURL); err != nil {
		problems = append(problems, err)
	}
	cfg.FEBaseURL = strings.TrimRight(cfg.FEBaseURL, "/")

	cfg.MailDriver = strings.ToLower(get(envMailDriver))
	switch cfg.MailDriver {
	case MailDriverLog:
		// Why: the log driver writes verification links to the server log, so only a local server may use it.
		if !cfg.publicURLIsLoopback() {
			problems = append(problems, fmt.Errorf("%s=%s is allowed only when %s points to localhost", envMailDriver, MailDriverLog, envPublicBaseURL))
		}
	case MailDriverResend:
		cfg.ResendAPIKey = get(envResendAPIKey)
		cfg.ResendFrom = get(envResendFrom)
		if cfg.ResendAPIKey == "" {
			problems = append(problems, fmt.Errorf("%s is required when %s=%s", envResendAPIKey, envMailDriver, MailDriverResend))
		}
		if _, err := mail.ParseAddress(cfg.ResendFrom); err != nil {
			problems = append(problems, fmt.Errorf("%s must be a mail address when %s=%s", envResendFrom, envMailDriver, MailDriverResend))
		}
	default:
		problems = append(problems, fmt.Errorf("%s must be %s or %s", envMailDriver, MailDriverResend, MailDriverLog))
	}
	return problems
}

// publicURLIsLoopback reports whether PublicBaseURL names this machine.
func (c Config) publicURLIsLoopback() bool {
	u, err := url.Parse(c.PublicBaseURL)
	return err == nil && isLoopbackHost(u.Hostname())
}
