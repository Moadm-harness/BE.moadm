package app

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const (
	DefaultAddr   = ":8080"
	DefaultDBPath = "./moadm.db"

	PaddleEnvSandbox    = "sandbox"
	PaddleEnvProduction = "production"
)

// Config is the server configuration. PaddleAPIKey is secret and is redacted by LogValue.
type Config struct {
	Addr            string
	DBPath          string
	PaddleAPIKey    string
	PaddleEnv       string
	PaddleBaseURL   string
	AllowedPriceIDs []string
}

// LoadConfig reads ADDR, DB_PATH, PADDLE_API_KEY, PADDLE_ENV, PADDLE_BASE_URL and PADDLE_ALLOWED_PRICE_IDS.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:          strings.TrimSpace(getenv("ADDR")),
		DBPath:        strings.TrimSpace(getenv("DB_PATH")),
		PaddleAPIKey:  strings.TrimSpace(getenv("PADDLE_API_KEY")),
		PaddleEnv:     strings.ToLower(strings.TrimSpace(getenv("PADDLE_ENV"))),
		PaddleBaseURL: strings.TrimSpace(getenv("PADDLE_BASE_URL")),
	}
	for _, id := range strings.Split(getenv("PADDLE_ALLOWED_PRICE_IDS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			cfg.AllowedPriceIDs = append(cfg.AllowedPriceIDs, id)
		}
	}
	if cfg.Addr == "" {
		cfg.Addr = DefaultAddr
	}
	if cfg.DBPath == "" {
		cfg.DBPath = DefaultDBPath
	}
	if cfg.PaddleEnv == "" {
		cfg.PaddleEnv = PaddleEnvSandbox
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	var errs []error
	if c.PaddleAPIKey == "" {
		errs = append(errs, errors.New("PADDLE_API_KEY 는 필수입니다"))
	}
	if len(c.AllowedPriceIDs) == 0 {
		errs = append(errs, errors.New("PADDLE_ALLOWED_PRICE_IDS 에 price id 가 하나 이상 필요합니다"))
	}
	if c.Addr == "" {
		errs = append(errs, errors.New("ADDR 는 필수입니다"))
	}
	if c.DBPath == "" {
		errs = append(errs, errors.New("DB_PATH 는 필수입니다"))
	}
	if _, err := c.paddleBaseURL(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c Config) paddleBaseURL() (string, error) {
	env := c.PaddleEnv
	if env == "" {
		env = PaddleEnvSandbox
	}
	if env != PaddleEnvSandbox && env != PaddleEnvProduction {
		return "", fmt.Errorf("PADDLE_ENV 는 %s 또는 %s 여야 합니다, 입력값 %q", PaddleEnvSandbox, PaddleEnvProduction, c.PaddleEnv)
	}
	if c.PaddleBaseURL == "" {
		if env == PaddleEnvProduction {
			return paddle.ProductionBaseURL, nil
		}
		return paddle.SandboxBaseURL, nil
	}
	// Why: the URL may carry userinfo credentials, so errors show only the redacted form.
	u, err := url.Parse(c.PaddleBaseURL)
	if err != nil {
		return "", errors.New("PADDLE_BASE_URL 은 절대 http(s) URL 이어야 합니다")
	}
	if u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		shown := *u
		shown.User = nil
		return "", fmt.Errorf("PADDLE_BASE_URL 은 절대 http(s) URL 이어야 합니다, 입력값 %q", shown.String())
	}
	if env == PaddleEnvProduction && u.Scheme != "https" {
		return "", errors.New("PADDLE_ENV=production 이면 PADDLE_BASE_URL 은 https 를 사용해야 합니다")
	}
	return c.PaddleBaseURL, nil
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// LogValue logs the configuration without the Paddle API key.
func (c Config) LogValue() slog.Value {
	host := ""
	if base, err := c.paddleBaseURL(); err == nil {
		host = hostOf(base)
	}
	return slog.GroupValue(
		slog.String("addr", c.Addr),
		slog.String("db_path", c.DBPath),
		slog.String("paddle_env", c.PaddleEnv),
		slog.String("paddle_host", host),
		slog.Bool("paddle_api_key_set", c.PaddleAPIKey != ""),
		slog.Int("allowed_price_ids", len(c.AllowedPriceIDs)),
	)
}
