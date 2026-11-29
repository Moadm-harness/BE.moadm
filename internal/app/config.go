package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	defaultPort          = 8080
	defaultDBPath        = "./data/moadm.db"
	minSecretBytes       = 32
	placeholderPrefix    = "CHANGE_ME_"
	envPort              = "MOADM_PORT"
	envDBPath            = "MOADM_DB_PATH"
	envJWTKeyName        = "MOADM_JWT_SECRET"
	envEncryptionKeyName = "MOADM_KEY_ENCRYPTION_SECRET"
	envPublicBaseURL     = "MOADM_PUBLIC_BASE_URL"
	envAllowedOrigins    = "MOADM_CORS_ALLOWED_ORIGINS"
	corsWildcardMarker   = "*"
)

const (
	envPaddleKeyName          = "MOADM_PADDLE_API_KEY"
	envPaddleHookKeyName      = "MOADM_PADDLE_WEBHOOK_SECRET"
	envPaddleMonthlyPriceName = "MOADM_PADDLE_PRICE_ID_MONTHLY"
	envPaddleYearlyPriceName  = "MOADM_PADDLE_PRICE_ID_YEARLY"
	envPaddleBaseURLName      = "MOADM_PADDLE_API_BASE_URL"
)

// Config is the validated server configuration.
type Config struct {
	Port                int
	DBPath              string
	JWTSecret           string
	KeyEncryptionSecret string
	PublicBaseURL       string
	CORSAllowedOrigins  []string

	PaddleAPIKey         string
	PaddleWebhookSecret  string
	PaddlePriceIDMonthly string
	PaddlePriceIDYearly  string
	PaddleAPIBaseURL     string
}

// LoadConfig reads and validates configuration through lookup.
func LoadConfig(lookup func(string) (string, bool)) (Config, error) {
	var problems []error
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}

	cfg := Config{Port: defaultPort, DBPath: defaultDBPath}
	if raw := get(envPort); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			problems = append(problems, fmt.Errorf("%s must be an integer from 1 to 65535", envPort))
		} else {
			cfg.Port = port
		}
	}
	if raw := get(envDBPath); raw != "" {
		cfg.DBPath = raw
	}

	cfg.JWTSecret = get(envJWTKeyName)
	cfg.KeyEncryptionSecret = get(envEncryptionKeyName)
	problems = append(problems, checkSecret(envJWTKeyName, cfg.JWTSecret), checkSecret(envEncryptionKeyName, cfg.KeyEncryptionSecret))
	if cfg.JWTSecret != "" && cfg.JWTSecret == cfg.KeyEncryptionSecret {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envEncryptionKeyName, envJWTKeyName))
	}

	cfg.PublicBaseURL = get(envPublicBaseURL)
	if cfg.PublicBaseURL == "" {
		cfg.PublicBaseURL = "http://localhost:" + strconv.Itoa(cfg.Port)
	}
	if err := checkPublicBaseURL(cfg.PublicBaseURL); err != nil {
		problems = append(problems, err)
	}
	cfg.PublicBaseURL = strings.TrimRight(cfg.PublicBaseURL, "/")

	for _, origin := range strings.Split(get(envAllowedOrigins), ",") {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			continue
		}
		if strings.Contains(origin, corsWildcardMarker) {
			problems = append(problems, fmt.Errorf("%s must not contain %q", envAllowedOrigins, corsWildcardMarker))
			continue
		}
		cfg.CORSAllowedOrigins = append(cfg.CORSAllowedOrigins, origin)
	}

	cfg.PaddleAPIKey = get(envPaddleKeyName)
	cfg.PaddleWebhookSecret = get(envPaddleHookKeyName)
	cfg.PaddlePriceIDMonthly = get(envPaddleMonthlyPriceName)
	cfg.PaddlePriceIDYearly = get(envPaddleYearlyPriceName)
	problems = append(problems,
		checkPaddleValue(envPaddleKeyName, cfg.PaddleAPIKey),
		checkPaddleValue(envPaddleHookKeyName, cfg.PaddleWebhookSecret),
		checkPaddleValue(envPaddleMonthlyPriceName, cfg.PaddlePriceIDMonthly),
		checkPaddleValue(envPaddleYearlyPriceName, cfg.PaddlePriceIDYearly))
	if cfg.PaddlePriceIDMonthly != "" && cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envPaddleYearlyPriceName, envPaddleMonthlyPriceName))
	}
	if cfg.PaddleAPIBaseURL = get(envPaddleBaseURLName); cfg.PaddleAPIBaseURL != "" {
		problems = append(problems, checkBaseURL(envPaddleBaseURLName, cfg.PaddleAPIBaseURL))
	}

	if err := errors.Join(problems...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// PlainHTTPOutsideLocalhost reports whether the public URL sends keys over plain HTTP to a remote host.
func (c Config) PlainHTTPOutsideLocalhost() bool {
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

func checkSecret(key, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is required", key)
	case strings.HasPrefix(value, placeholderPrefix):
		return fmt.Errorf("%s still has the %s placeholder value", key, placeholderPrefix)
	case len(value) < minSecretBytes:
		return fmt.Errorf("%s must be at least %d bytes", key, minSecretBytes)
	}
	return nil
}

func checkPublicBaseURL(raw string) error {
	bad := fmt.Errorf("%s must be an http(s) URL with a host and without userinfo, query, fragment, quotes, or spaces", envPublicBaseURL)
	if strings.ContainsAny(raw, "'?#") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return bad
	}
	return nil
}

func checkPaddleValue(key, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is required", key)
	case strings.HasPrefix(value, placeholderPrefix):
		return fmt.Errorf("%s still has the %s placeholder value", key, placeholderPrefix)
	}
	return nil
}

// Why: the SDK keeps only the scheme and host, so a path is refused, and plain http would send the API key unencrypted.
func checkBaseURL(key, raw string) error {
	bad := fmt.Errorf("%s must be an https URL, or http for localhost, with a host and without userinfo, path, query, or fragment", key)
	if strings.ContainsAny(raw, "?#") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return bad
	}
	if u.Scheme == "https" || (u.Scheme == "http" && isLoopbackHost(u.Hostname())) {
		return nil
	}
	return bad
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
