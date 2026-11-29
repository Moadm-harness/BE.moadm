package app

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const (
	envPaddleKeyName          = "MOADM_PADDLE_API_KEY"
	envPaddleEnv              = "MOADM_PADDLE_ENV"
	envPaddleBaseURL          = "MOADM_PADDLE_BASE_URL"
	envRemovedAllowedPriceIDs = "MOADM_PADDLE_ALLOWED_PRICE_IDS"

	PaddleEnvSandbox    = "sandbox"
	PaddleEnvProduction = "production"
)

func loadPaddle(get func(string) string, cfg *Config) []error {
	cfg.PaddleAPIKey = get(envPaddleKeyName)
	cfg.PaddleEnv = strings.ToLower(get(envPaddleEnv))
	if cfg.PaddleEnv == "" {
		cfg.PaddleEnv = PaddleEnvSandbox
	}
	cfg.PaddleBaseURL = get(envPaddleBaseURL)
	// Why: dropping the variable silently would turn /mcp off for a deployment that upgrades without the new price IDs.
	if get(envRemovedAllowedPriceIDs) != "" {
		cfg.IgnoredSettings = append(cfg.IgnoredSettings, envRemovedAllowedPriceIDs)
	}
	if cfg.PaddleAPIKey == "" {
		return nil
	}
	if _, err := cfg.paddleBaseURL(); err != nil {
		return []error{err}
	}
	return nil
}

// SaaSInfoEnabled reports whether /mcp is served. It follows SubscriptionEnabled because /mcp uses the same
// subscription table as the kit APIs; without it /mcp answers 503 SAASINFO_DISABLED.
func (c Config) SaaSInfoEnabled() bool {
	return c.SubscriptionEnabled()
}

// PaddleAPIBaseURL returns the Paddle API base URL for PaddleEnv, or the validated override.
func (c Config) PaddleAPIBaseURL() string {
	base, _ := c.paddleBaseURL()
	return base
}

func (c Config) paddleBaseURL() (string, error) {
	if c.PaddleEnv != PaddleEnvSandbox && c.PaddleEnv != PaddleEnvProduction {
		return "", fmt.Errorf("%s must be %s or %s, got %q", envPaddleEnv, PaddleEnvSandbox, PaddleEnvProduction, c.PaddleEnv)
	}
	if c.PaddleBaseURL == "" {
		if c.PaddleEnv == PaddleEnvProduction {
			return paddle.ProductionBaseURL, nil
		}
		return paddle.SandboxBaseURL, nil
	}
	// Why: the URL may carry userinfo credentials, so errors show it only without userinfo.
	u, err := url.Parse(c.PaddleBaseURL)
	if err != nil {
		return "", fmt.Errorf("%s must be an absolute http(s) URL", envPaddleBaseURL)
	}
	if u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		shown := *u
		shown.User = nil
		return "", fmt.Errorf("%s must be an absolute http(s) URL, got %q", envPaddleBaseURL, shown.String())
	}
	if c.PaddleEnv == PaddleEnvProduction && u.Scheme != "https" {
		return "", errors.New(envPaddleBaseURL + " must use https when " + envPaddleEnv + "=production")
	}
	return c.PaddleBaseURL, nil
}

// LogValue logs the configuration without any secret.
func (c Config) LogValue() slog.Value {
	host := ""
	if u, err := url.Parse(c.PaddleAPIBaseURL()); err == nil {
		host = u.Host
	}
	return slog.GroupValue(
		slog.Int("port", c.Port),
		slog.String("db_path", c.DBPath),
		slog.String("public_base_url", c.PublicBaseURL),
		slog.Int("cors_allowed_origins", len(c.CORSAllowedOrigins)),
		slog.Bool("saasinfo_enabled", c.SaaSInfoEnabled()),
		slog.String("paddle_env", c.PaddleEnv),
		slog.String("paddle_host", host),
	)
}
