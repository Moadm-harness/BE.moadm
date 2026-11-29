package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const (
	defaultPort          = 8080
	defaultDBPath        = "./data/moadm.db"
	defaultStorageDir    = "./data/files"
	defaultPaddleAPIBase = "https://api.paddle.com"
	minSecretBytes       = 32
	placeholderPrefix    = "CHANGE_ME_"
	envPort              = "MOADM_PORT"
	envDBPath            = "MOADM_DB_PATH"
	envJWTKeyName        = "MOADM_JWT_SECRET"
	envEncryptionKeyName = "MOADM_KEY_ENCRYPTION_SECRET"
	envPublicBaseURL     = "MOADM_PUBLIC_BASE_URL"
	envAllowedOrigins    = "MOADM_CORS_ALLOWED_ORIGINS"
	envStorageDir        = "MOADM_STORAGE_DIR"
	envPaddleKeyName     = "MOADM_PADDLE_API_KEY"
	envPaddleWebhookName = "MOADM_PADDLE_WEBHOOK_SECRET"
	envPaddleAPIBase     = "MOADM_PADDLE_API_BASE"
	corsWildcardMarker   = "*"
)

// Config is the validated server configuration.
type Config struct {
	Port                int
	DBPath              string
	JWTSecret           string
	KeyEncryptionSecret string
	PublicBaseURL       string
	CORSAllowedOrigins  []string
	StorageDir          string
	PaddleAPIKey        string
	PaddleWebhookSecret string
	PaddleAPIBase       string
}

// LoadConfig reads and validates configuration through lookup.
func LoadConfig(lookup func(string) (string, bool)) (Config, error) {
	var problems []error
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}

	cfg := Config{Port: defaultPort, DBPath: defaultDBPath, StorageDir: defaultStorageDir, PaddleAPIBase: defaultPaddleAPIBase}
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
	if raw := get(envStorageDir); raw != "" {
		cfg.StorageDir = raw
	}

	cfg.JWTSecret = get(envJWTKeyName)
	cfg.KeyEncryptionSecret = get(envEncryptionKeyName)
	problems = append(problems, checkSecret(envJWTKeyName, cfg.JWTSecret), checkSecret(envEncryptionKeyName, cfg.KeyEncryptionSecret))
	if cfg.JWTSecret != "" && cfg.JWTSecret == cfg.KeyEncryptionSecret {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envEncryptionKeyName, envJWTKeyName))
	}

	cfg.PaddleAPIKey = get(envPaddleKeyName)
	cfg.PaddleWebhookSecret = get(envPaddleWebhookName)
	problems = append(problems, checkRequired(envPaddleKeyName, cfg.PaddleAPIKey), checkSecret(envPaddleWebhookName, cfg.PaddleWebhookSecret))
	if raw := get(envPaddleAPIBase); raw != "" {
		cfg.PaddleAPIBase = strings.TrimRight(raw, "/")
	}
	if err := paddle.CheckAPIBase(cfg.PaddleAPIBase); err != nil {
		problems = append(problems, fmt.Errorf("%s: %w", envPaddleAPIBase, err))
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
	if err := checkRequired(key, value); err != nil {
		return err
	}
	if len(value) < minSecretBytes {
		return fmt.Errorf("%s must be at least %d bytes", key, minSecretBytes)
	}
	return nil
}

func checkRequired(key, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is required", key)
	case strings.HasPrefix(value, placeholderPrefix):
		return fmt.Errorf("%s still has the %s placeholder value", key, placeholderPrefix)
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
