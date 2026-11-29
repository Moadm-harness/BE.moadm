package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
)

const (
	minJWTSecretBytes = 32
	masterKeyBytes    = 32
)

// Config holds the validated server settings.
type Config struct {
	Env           string
	Addr          string
	PublicBaseURL string
	FEBaseURL     string
	DatabasePath  string
	JWTSecret     []byte
	MasterKey     []byte
	MailDriver    string
	SMTP          SMTPConfig
	Resend        ResendConfig
}

// ResendConfig holds the Resend HTTP API mail settings.
type ResendConfig struct {
	APIKey string
	From   string
}

// SMTPConfig holds the SMTP mail settings.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// Load reads and validates the settings from getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Env:          valueOr(getenv("SAFEINFRA_ENV"), "prod"),
		Addr:         valueOr(getenv("ADDR"), ":8080"),
		DatabasePath: valueOr(getenv("DATABASE_PATH"), "./safeinfra.db"),
		JWTSecret:    []byte(getenv("JWT_SECRET")),
		MailDriver:   strings.TrimSpace(getenv("MAIL_DRIVER")),
	}
	var errs []error
	if cfg.Env != "dev" && cfg.Env != "prod" {
		errs = append(errs, errors.New("SAFEINFRA_ENV must be dev or prod"))
	}
	var err error
	if cfg.PublicBaseURL, err = baseURL("PUBLIC_BASE_URL", getenv("PUBLIC_BASE_URL")); err != nil {
		errs = append(errs, err)
	}
	if cfg.FEBaseURL, err = baseURL("FE_BASE_URL", getenv("FE_BASE_URL")); err != nil {
		errs = append(errs, err)
	}
	if len(cfg.JWTSecret) < minJWTSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d bytes", minJWTSecretBytes))
	}
	if cfg.MasterKey, err = masterKey(getenv("CREDENTIAL_MASTER_KEY")); err != nil {
		errs = append(errs, err)
	}
	switch cfg.MailDriver {
	case "log":
		// Why: the log driver writes login tokens to the server log.
		if cfg.Env != "dev" {
			errs = append(errs, errors.New("MAIL_DRIVER=log is allowed only when SAFEINFRA_ENV=dev"))
		}
	case "smtp":
		if cfg.SMTP, err = smtpConfig(getenv); err != nil {
			errs = append(errs, err)
		}
	case "resend":
		if cfg.Resend, err = resendConfig(getenv); err != nil {
			errs = append(errs, err)
		}
	default:
		errs = append(errs, errors.New("MAIL_DRIVER must be smtp, resend or log"))
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func valueOr(v, fallback string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return fallback
}

func baseURL(name, raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%s must be an absolute http or https URL", name)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%s must not have user info, a query or a fragment", name)
	}
	return raw, nil
}

func masterKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("CREDENTIAL_MASTER_KEY is required")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(raw)
	if err != nil || len(key) != masterKeyBytes {
		return nil, fmt.Errorf("CREDENTIAL_MASTER_KEY must be standard base64 of exactly %d bytes", masterKeyBytes)
	}
	return key, nil
}

func smtpConfig(getenv func(string) string) (SMTPConfig, error) {
	c := SMTPConfig{
		Host:     strings.TrimSpace(getenv("SMTP_HOST")),
		Username: getenv("SMTP_USERNAME"),
		Password: getenv("SMTP_PASSWORD"),
		From:     strings.TrimSpace(getenv("SMTP_FROM")),
	}
	var errs []error
	if c.Host == "" {
		errs = append(errs, errors.New("SMTP_HOST is required when MAIL_DRIVER=smtp"))
	}
	port, err := strconv.Atoi(strings.TrimSpace(getenv("SMTP_PORT")))
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, errors.New("SMTP_PORT must be a port number when MAIL_DRIVER=smtp"))
	}
	c.Port = port
	if _, err := mail.ParseAddress(c.From); err != nil {
		errs = append(errs, errors.New("SMTP_FROM must be a mail address when MAIL_DRIVER=smtp"))
	}
	if (c.Username == "") != (c.Password == "") {
		errs = append(errs, errors.New("SMTP_USERNAME and SMTP_PASSWORD must be set together"))
	}
	return c, errors.Join(errs...)
}

func resendConfig(getenv func(string) string) (ResendConfig, error) {
	c := ResendConfig{
		APIKey: strings.TrimSpace(getenv("RESEND_API_KEY")),
		From:   strings.TrimSpace(getenv("RESEND_FROM")),
	}
	var errs []error
	if c.APIKey == "" {
		errs = append(errs, errors.New("RESEND_API_KEY is required when MAIL_DRIVER=resend"))
	}
	if _, err := mail.ParseAddress(c.From); err != nil {
		errs = append(errs, errors.New("RESEND_FROM must be a mail address when MAIL_DRIVER=resend"))
	}
	return c, errors.Join(errs...)
}
