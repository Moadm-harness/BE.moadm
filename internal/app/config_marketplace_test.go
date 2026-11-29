package app_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// marketplaceEnv is validEnv with every Paddle value that paid purchases need.
func marketplaceEnv(changes map[string]string) map[string]string {
	env := validEnv()
	env["MOADM_PADDLE_API_KEY"] = strings.Repeat("p", 40)
	env["MOADM_PADDLE_ALLOWED_PRICE_IDS"] = "pri_a"
	env["MOADM_PADDLE_WEBHOOK_SECRET"] = strings.Repeat("w", 40)
	for k, v := range changes {
		if v == "" {
			delete(env, k)
			continue
		}
		env[k] = v
	}
	return env
}

func TestLoadConfig_MarketplaceDefaults(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(validEnv()))
	if err != nil {
		t.Fatalf("LoadConfig(valid env) error = %v", err)
	}
	if cfg.StorageDir != "./data/files" {
		t.Errorf("StorageDir = %q, want ./data/files", cfg.StorageDir)
	}
	if cfg.PaddleAPIKey != "" || cfg.PaddleWebhookSecret != "" {
		t.Errorf("Paddle values are set without any Paddle setting")
	}

	cfg, err = app.LoadConfig(lookupFrom(marketplaceEnv(nil)))
	if err != nil {
		t.Fatalf("LoadConfig(marketplace env) error = %v", err)
	}
	if cfg.PaddleAPIKey != strings.Repeat("p", 40) || cfg.PaddleWebhookSecret != strings.Repeat("w", 40) {
		t.Errorf("Paddle secrets were not loaded as given")
	}
	if got := cfg.PaddleAPIBaseURL(); got != paddle.SandboxBaseURL {
		t.Errorf("PaddleAPIBaseURL = %q, want the sandbox default %s", got, paddle.SandboxBaseURL)
	}
}

func TestLoadConfig_MarketplaceAccepted(t *testing.T) {
	storageDir := func(c app.Config) string { return c.StorageDir }
	apiBase := func(c app.Config) string { return c.PaddleAPIBaseURL() }
	apiKey := func(c app.Config) string { return c.PaddleAPIKey }
	webhookSecret := func(c app.Config) string { return c.PaddleWebhookSecret }
	cases := map[string]struct {
		changes map[string]string
		got     func(app.Config) string
		want    string
	}{
		"storage_dir":             {map[string]string{"MOADM_STORAGE_DIR": "/var/lib/moadm/files"}, storageDir, "/var/lib/moadm/files"},
		"production_env":          {map[string]string{"MOADM_PADDLE_ENV": "production"}, apiBase, paddle.ProductionBaseURL},
		"sandbox_env":             {map[string]string{"MOADM_PADDLE_ENV": "sandbox"}, apiBase, paddle.SandboxBaseURL},
		"loopback_base_url":       {map[string]string{"MOADM_PADDLE_BASE_URL": "http://127.0.0.1:8090"}, apiBase, "http://127.0.0.1:8090"},
		"short_paddle_api_key":    {map[string]string{"MOADM_PADDLE_API_KEY": "pdl_short"}, apiKey, "pdl_short"},
		"api_key_missing":         {map[string]string{"MOADM_PADDLE_API_KEY": ""}, apiKey, ""},
		"webhook_secret_missing":  {map[string]string{"MOADM_PADDLE_WEBHOOK_SECRET": ""}, webhookSecret, ""},
		"removed_api_base_unused": {map[string]string{"MOADM_PADDLE_API_BASE": "http://api.paddle.com"}, apiBase, paddle.SandboxBaseURL},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, err := app.LoadConfig(lookupFrom(marketplaceEnv(tc.changes)))
			if err != nil {
				t.Fatalf("LoadConfig(%v) error = %v", tc.changes, err)
			}
			if got := tc.got(cfg); got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadConfig_MarketplaceRejected(t *testing.T) {
	cases := map[string]map[string]string{
		"webhook_secret_31_bytes":           {"MOADM_PADDLE_WEBHOOK_SECRET": strings.Repeat("w", 31)},
		"webhook_secret_change_me":          {"MOADM_PADDLE_WEBHOOK_SECRET": "CHANGE_ME_" + strings.Repeat("w", 40)},
		"weak_webhook_secret_without_key":   {"MOADM_PADDLE_API_KEY": "", "MOADM_PADDLE_WEBHOOK_SECRET": strings.Repeat("w", 31)},
		"paddle_env_unknown":                {"MOADM_PADDLE_ENV": "live"},
		"base_url_not_url":                  {"MOADM_PADDLE_BASE_URL": "api.paddle.com"},
		"base_url_ftp":                      {"MOADM_PADDLE_BASE_URL": "ftp://api.paddle.com"},
		"base_url_plain_http_in_production": {"MOADM_PADDLE_ENV": "production", "MOADM_PADDLE_BASE_URL": "http://127.0.0.1:8090"},
		"api_key_without_allowed_price_ids": {"MOADM_PADDLE_ALLOWED_PRICE_IDS": ""},
	}
	for name, changes := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := app.LoadConfig(lookupFrom(marketplaceEnv(changes))); err == nil {
				t.Errorf("LoadConfig accepted %v", changes)
			}
		})
	}
}

func TestLoadConfig_MarketplacePaymentEnabled(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want bool
	}{
		"no_paddle_values":    {validEnv(), false},
		"all_paddle_values":   {marketplaceEnv(nil), true},
		"api_key_only":        {marketplaceEnv(map[string]string{"MOADM_PADDLE_WEBHOOK_SECRET": ""}), false},
		"webhook_secret_only": {marketplaceEnv(map[string]string{"MOADM_PADDLE_API_KEY": ""}), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, err := app.LoadConfig(lookupFrom(tc.env))
			if err != nil {
				t.Fatalf("LoadConfig error = %v", err)
			}
			if got := cfg.MarketplacePaymentEnabled(); got != tc.want {
				t.Errorf("MarketplacePaymentEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}
