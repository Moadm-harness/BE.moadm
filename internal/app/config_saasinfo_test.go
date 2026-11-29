package app_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const testPaddleKey = "pdl_sdbx_apikey_secret_value"

func paddleEnv(extra map[string]string) map[string]string {
	env := validEnv()
	env["MOADM_PADDLE_API_KEY"] = testPaddleKey
	env["MOADM_PADDLE_WEBHOOK_SECRET"] = strings.Repeat("w", 40)
	env["MOADM_PADDLE_PRICE_ID_MONTHLY"] = "pri_monthly"
	env["MOADM_PADDLE_PRICE_ID_YEARLY"] = "pri_yearly"
	for k, v := range extra {
		if v == "" {
			delete(env, k)
			continue
		}
		env[k] = v
	}
	return env
}

func TestEC23_LoadConfig_PaddleOptional(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(validEnv()))
	if err != nil {
		t.Fatalf("LoadConfig(no paddle) error = %v, want nil", err)
	}
	if cfg.SaaSInfoEnabled() {
		t.Error("SaaSInfoEnabled = true without MOADM_PADDLE_API_KEY, want false")
	}

	env := validEnv()
	env["MOADM_PADDLE_ENV"] = "bogus"
	if _, err := app.LoadConfig(lookupFrom(env)); err != nil {
		t.Errorf("LoadConfig(paddle env without key) error = %v, want nil (feature off)", err)
	}
}

func TestLoadConfig_PaddleEnabled(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(paddleEnv(nil)))
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if !cfg.SaaSInfoEnabled() || cfg.PaddleEnv != app.PaddleEnvSandbox || cfg.PaddleAPIBaseURL() != paddle.SandboxBaseURL {
		t.Errorf("cfg = enabled %v env %q base %q, want enabled sandbox default", cfg.SaaSInfoEnabled(), cfg.PaddleEnv, cfg.PaddleAPIBaseURL())
	}

	prod, err := app.LoadConfig(lookupFrom(paddleEnv(map[string]string{"MOADM_PADDLE_ENV": " Production "})))
	if err != nil || prod.PaddleAPIBaseURL() != paddle.ProductionBaseURL {
		t.Errorf("production base = %q, %v; want %s", prod.PaddleAPIBaseURL(), err, paddle.ProductionBaseURL)
	}
	override, err := app.LoadConfig(lookupFrom(paddleEnv(map[string]string{"MOADM_PADDLE_BASE_URL": "http://127.0.0.1:9999"})))
	if err != nil || override.PaddleAPIBaseURL() != "http://127.0.0.1:9999" {
		t.Errorf("override base = %q, %v; want http://127.0.0.1:9999", override.PaddleAPIBaseURL(), err)
	}
}

// /mcp shares the subscriptions table with the kit APIs, so it is served only when the subscription is configured.
func TestLoadConfig_SaaSInfoFollowsSubscription(t *testing.T) {
	apiKeyOnly, err := app.LoadConfig(lookupFrom(paddleEnv(map[string]string{
		"MOADM_PADDLE_PRICE_ID_MONTHLY": "",
		"MOADM_PADDLE_PRICE_ID_YEARLY":  "",
	})))
	if err != nil {
		t.Fatalf("LoadConfig(api key only) error = %v", err)
	}
	if apiKeyOnly.SaaSInfoEnabled() || apiKeyOnly.SubscriptionEnabled() {
		t.Errorf("api key only: SaaSInfoEnabled = %v, SubscriptionEnabled = %v, want both false", apiKeyOnly.SaaSInfoEnabled(), apiKeyOnly.SubscriptionEnabled())
	}

	full, err := app.LoadConfig(lookupFrom(paddleEnv(nil)))
	if err != nil {
		t.Fatalf("LoadConfig(full) error = %v", err)
	}
	if !full.SaaSInfoEnabled() || !full.SubscriptionEnabled() {
		t.Errorf("full: SaaSInfoEnabled = %v, SubscriptionEnabled = %v, want both true", full.SaaSInfoEnabled(), full.SubscriptionEnabled())
	}
}

func TestLoadConfig_PaddleRejectsInvalid(t *testing.T) {
	cases := map[string]struct {
		extra map[string]string
		name  string
	}{
		"unknown env":          {map[string]string{"MOADM_PADDLE_ENV": "staging"}, "MOADM_PADDLE_ENV"},
		"base url not http":    {map[string]string{"MOADM_PADDLE_BASE_URL": "ftp://paddle.example.org"}, "MOADM_PADDLE_BASE_URL"},
		"base url relative":    {map[string]string{"MOADM_PADDLE_BASE_URL": "/v1"}, "MOADM_PADDLE_BASE_URL"},
		"production over http": {map[string]string{"MOADM_PADDLE_ENV": "production", "MOADM_PADDLE_BASE_URL": "http://paddle.example.org"}, "MOADM_PADDLE_BASE_URL"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := app.LoadConfig(lookupFrom(paddleEnv(tc.extra)))
			if err == nil {
				t.Fatal("LoadConfig error = nil, want failure")
			}
			if !strings.Contains(err.Error(), tc.name) {
				t.Errorf("error %q does not name %s", err, tc.name)
			}
			if strings.Contains(err.Error(), testPaddleKey) {
				t.Errorf("error %q leaks the Paddle API key", err)
			}
		})
	}
}

func TestLoadConfig_QS4_BaseURLErrorHidesUserinfo(t *testing.T) {
	cases := map[string]struct{ raw, secret string }{
		"password":     {"ftp://user:s3cr3t-pass@paddle.example.org", "s3cr3t-pass"},
		"parse failed": {"http://user:s3cr3t-pass@[::1", "s3cr3t-pass"},
		"username":     {"ftp://sk_live_token_value@paddle.example.org", "sk_live_token_value"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := app.LoadConfig(lookupFrom(paddleEnv(map[string]string{"MOADM_PADDLE_BASE_URL": tc.raw})))
			if err == nil {
				t.Fatal("LoadConfig error = nil, want failure")
			}
			if !strings.Contains(err.Error(), "MOADM_PADDLE_BASE_URL") {
				t.Errorf("error %q does not name MOADM_PADDLE_BASE_URL", err)
			}
			if strings.Contains(err.Error(), tc.secret) {
				t.Errorf("error %q leaks URL userinfo", err)
			}
		})
	}
}

func TestConfig_LogValueHidesSecrets(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(paddleEnv(nil)))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("start", "config", cfg)
	out := buf.String()
	for _, secret := range []string{testPaddleKey, cfg.JWTSecret, cfg.KeyEncryptionSecret} {
		if strings.Contains(out, secret) {
			t.Errorf("log %s contains a secret", out)
		}
	}
	if !strings.Contains(out, "sandbox-api.paddle.com") {
		t.Errorf("log %s does not show the Paddle host", out)
	}
}

func TestLoadConfig_RemovedAllowedPriceIDsIsReported(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(paddleEnv(map[string]string{"MOADM_PADDLE_ALLOWED_PRICE_IDS": "pri_old"})))
	if err != nil {
		t.Fatalf("LoadConfig error = %v, want nil (the value is ignored)", err)
	}
	if len(cfg.IgnoredSettings) != 1 || cfg.IgnoredSettings[0] != "MOADM_PADDLE_ALLOWED_PRICE_IDS" {
		t.Errorf("IgnoredSettings = %v, want the removed variable", cfg.IgnoredSettings)
	}
	clean, err := app.LoadConfig(lookupFrom(paddleEnv(nil)))
	if err != nil || len(clean.IgnoredSettings) != 0 {
		t.Errorf("IgnoredSettings = %v (err %v), want none", clean.IgnoredSettings, err)
	}
}
