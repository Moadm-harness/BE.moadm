package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

func prodPaddleEnv() map[string]string {
	env := baseEnv()
	env["MAIL_DRIVER"] = "resend"
	env["RESEND_API_KEY"] = "re_key"
	env["RESEND_FROM"] = "no-reply@example.com"
	env["PADDLE_API_KEY"] = "pdl_live_key"
	env["PADDLE_ALLOWED_PRICE_IDS"] = " pri_a , ,pri_b "
	return env
}

func TestLoadPaddle_EC09(t *testing.T) {
	t.Run("prod에 API key와 허용 price가 있으면 구독 확인이 켜진다", func(t *testing.T) {
		cfg, err := load(prodPaddleEnv())
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.SubscriptionEnabled() || cfg.Paddle.APIKey != "pdl_live_key" {
			t.Errorf("SubscriptionEnabled = %v, APIKey = %q; want true and pdl_live_key", cfg.SubscriptionEnabled(), cfg.Paddle.APIKey)
		}
		if !slices.Equal(cfg.Paddle.AllowedPriceIDs, []string{"pri_a", "pri_b"}) || cfg.Paddle.BaseURL != paddle.SandboxBaseURL {
			t.Errorf("Paddle = %+v, want prices [pri_a pri_b] and the sandbox URL", cfg.Paddle)
		}
	})

	cases := []struct {
		name    string
		unset   string
		wantErr string
	}{
		{"prod에 PADDLE_API_KEY 없음", "PADDLE_API_KEY", "PADDLE_API_KEY is required when SAFEINFRA_ENV=prod"},
		{"prod에 PADDLE_ALLOWED_PRICE_IDS 없음", "PADDLE_ALLOWED_PRICE_IDS", "PADDLE_ALLOWED_PRICE_IDS needs at least one price id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := prodPaddleEnv()
			delete(env, tc.unset)

			cfg, err := load(env)

			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
			if cfg.SubscriptionEnabled() || cfg.Addr != "" {
				t.Errorf("Load returned a usable config %+v with the error", cfg)
			}
		})
	}
}
