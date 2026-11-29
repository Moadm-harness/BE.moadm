package config

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

const minJWTSecretBytes = 32

// Config holds the validated server settings.
type Config struct {
	Port         string
	DatabasePath string
	JWTSecret    string
	FrontendURL  string
	CORSOrigin   string
	Mailer       string

	SMTPHost     string
	SMTPPort     string
	SMTPUser     string
	SMTPPassword string
	MailFrom     string

	PaddleAPIKey         string
	PaddleAPIBaseURL     string
	PaddleWebhookSecret  string
	PaddlePriceIDMonthly string
	PaddlePriceIDYearly  string
}

// Load reads the settings through getenv and validates them.
func Load(getenv func(string) string) (*Config, error) {
	cfg := &Config{
		Port:                 valueOr(getenv("PORT"), "8080"),
		DatabasePath:         valueOr(getenv("DATABASE_PATH"), "./moadm.db"),
		JWTSecret:            getenv("JWT_SECRET"),
		Mailer:               getenv("MAILER"),
		SMTPHost:             getenv("SMTP_HOST"),
		SMTPPort:             getenv("SMTP_PORT"),
		SMTPUser:             getenv("SMTP_USER"),
		SMTPPassword:         getenv("SMTP_PASSWORD"),
		MailFrom:             getenv("MAIL_FROM"),
		PaddleAPIKey:         getenv("PADDLE_API_KEY"),
		PaddleAPIBaseURL:     getenv("PADDLE_API_BASE_URL"),
		PaddleWebhookSecret:  getenv("PADDLE_WEBHOOK_SECRET"),
		PaddlePriceIDMonthly: getenv("PADDLE_PRICE_ID_MONTHLY"),
		PaddlePriceIDYearly:  getenv("PADDLE_PRICE_ID_YEARLY"),
	}

	var errs []error
	require := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			errs = append(errs, errors.New(name+" is required"))
		}
	}

	if len(cfg.JWTSecret) < minJWTSecretBytes {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}

	frontendURL, corsOrigin, err := parseFrontendURL(getenv("FRONTEND_URL"))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.FrontendURL, cfg.CORSOrigin = frontendURL, corsOrigin

	switch cfg.Mailer {
	case "log":
	case "smtp":
		require("SMTP_HOST", cfg.SMTPHost)
		require("SMTP_PORT", cfg.SMTPPort)
		require("MAIL_FROM", cfg.MailFrom)
	default:
		errs = append(errs, errors.New("MAILER must be smtp or log"))
	}

	require("PADDLE_API_KEY", cfg.PaddleAPIKey)
	require("PADDLE_WEBHOOK_SECRET", cfg.PaddleWebhookSecret)
	require("PADDLE_PRICE_ID_MONTHLY", cfg.PaddlePriceIDMonthly)
	require("PADDLE_PRICE_ID_YEARLY", cfg.PaddlePriceIDYearly)
	if cfg.PaddlePriceIDMonthly != "" && cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly {
		errs = append(errs, errors.New("PADDLE_PRICE_ID_MONTHLY and PADDLE_PRICE_ID_YEARLY must differ"))
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

func parseFrontendURL(raw string) (linkBase, origin string, err error) {
	invalid := errors.New("FRONTEND_URL must be an http or https URL with a host and without user info, query, or fragment")
	u, parseErr := url.Parse(raw)
	if parseErr != nil || strings.ContainsAny(raw, "?#") || u.User != nil || u.Opaque != "" {
		return "", "", invalid
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return "", "", invalid
	}

	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	origin = scheme + "://" + host
	if strings.Contains(host, ":") {
		origin = scheme + "://[" + host + "]"
	}
	if port != "" {
		origin = scheme + "://" + net.JoinHostPort(host, port)
	}
	return strings.TrimRight(raw, "/"), origin, nil
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
