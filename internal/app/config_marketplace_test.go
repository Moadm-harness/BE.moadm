package app_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func TestLoadConfig_MarketplaceDefaults(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(validEnv()))
	if err != nil {
		t.Fatalf("LoadConfig(valid env) error = %v", err)
	}
	if cfg.StorageDir != "./data/files" {
		t.Errorf("StorageDir = %q, want ./data/files", cfg.StorageDir)
	}
	if cfg.PaddleAPIBase != "https://api.paddle.com" {
		t.Errorf("PaddleAPIBase = %q, want https://api.paddle.com", cfg.PaddleAPIBase)
	}
	if cfg.PaddleAPIKey != strings.Repeat("p", 40) || cfg.PaddleWebhookSecret != strings.Repeat("w", 40) {
		t.Errorf("Paddle secrets were not loaded as given")
	}
}

func TestLoadConfig_MarketplaceAccepted(t *testing.T) {
	cases := map[string]struct{ key, value, want string }{
		"storage_dir":          {"MOADM_STORAGE_DIR", "/var/lib/moadm/files", "/var/lib/moadm/files"},
		"sandbox_api":          {"MOADM_PADDLE_API_BASE", "https://sandbox-api.paddle.com", "https://sandbox-api.paddle.com"},
		"trailing_slash":       {"MOADM_PADDLE_API_BASE", "https://sandbox-api.paddle.com/", "https://sandbox-api.paddle.com"},
		"loopback_http":        {"MOADM_PADDLE_API_BASE", "http://127.0.0.1:8090", "http://127.0.0.1:8090"},
		"localhost_http":       {"MOADM_PADDLE_API_BASE", "http://localhost:8090", "http://localhost:8090"},
		"ipv6_loopback_http":   {"MOADM_PADDLE_API_BASE", "http://[::1]:8090", "http://[::1]:8090"},
		"short_paddle_api_key": {"MOADM_PADDLE_API_KEY", "pdl_short", "pdl_short"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := validEnv()
			env[tc.key] = tc.value
			cfg, err := app.LoadConfig(lookupFrom(env))
			if err != nil {
				t.Fatalf("LoadConfig(%s=%q) error = %v", tc.key, tc.value, err)
			}
			got := map[string]string{
				"MOADM_STORAGE_DIR":     cfg.StorageDir,
				"MOADM_PADDLE_API_BASE": cfg.PaddleAPIBase,
				"MOADM_PADDLE_API_KEY":  cfg.PaddleAPIKey,
			}[tc.key]
			if got != tc.want {
				t.Errorf("%s = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

func TestLoadConfig_MarketplaceRejected(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		value  string
		remove bool
	}{
		{name: "paddle_api_key_missing", key: "MOADM_PADDLE_API_KEY", remove: true},
		{name: "paddle_api_key_blank", key: "MOADM_PADDLE_API_KEY", value: "   "},
		{name: "paddle_api_key_change_me", key: "MOADM_PADDLE_API_KEY", value: "CHANGE_ME_paddle_api_key"},
		{name: "webhook_secret_missing", key: "MOADM_PADDLE_WEBHOOK_SECRET", remove: true},
		{name: "webhook_secret_31_bytes", key: "MOADM_PADDLE_WEBHOOK_SECRET", value: strings.Repeat("w", 31)},
		{name: "webhook_secret_change_me", key: "MOADM_PADDLE_WEBHOOK_SECRET", value: "CHANGE_ME_" + strings.Repeat("w", 40)},
		{name: "api_base_plain_http_remote", key: "MOADM_PADDLE_API_BASE", value: "http://api.paddle.com"},
		{name: "api_base_not_url", key: "MOADM_PADDLE_API_BASE", value: "api.paddle.com"},
		{name: "api_base_ftp", key: "MOADM_PADDLE_API_BASE", value: "ftp://api.paddle.com"},
		{name: "api_base_userinfo", key: "MOADM_PADDLE_API_BASE", value: "https://user:pass@api.paddle.com"},
		{name: "api_base_query", key: "MOADM_PADDLE_API_BASE", value: "https://api.paddle.com?x=1"},
		{name: "api_base_fragment", key: "MOADM_PADDLE_API_BASE", value: "https://api.paddle.com#x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			if tc.remove {
				delete(env, tc.key)
			} else {
				env[tc.key] = tc.value
			}
			if _, err := app.LoadConfig(lookupFrom(env)); err == nil {
				t.Errorf("LoadConfig accepted %s=%q", tc.key, tc.value)
			}
		})
	}
}
