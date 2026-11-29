package app_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func validEnv() map[string]string {
	return map[string]string{
		"MOADM_PORT":                  "8080",
		"MOADM_DB_PATH":               "./data/test.db",
		"MOADM_JWT_SECRET":            strings.Repeat("j", 40),
		"MOADM_KEY_ENCRYPTION_SECRET": strings.Repeat("k", 40),
		"MOADM_PUBLIC_BASE_URL":       "https://kit.example.com",

		"MOADM_PADDLE_API_KEY":          "test-paddle-api-key",
		"MOADM_PADDLE_WEBHOOK_SECRET":   "test-paddle-webhook-key",
		"MOADM_PADDLE_PRICE_ID_MONTHLY": "pri_test_month",
		"MOADM_PADDLE_PRICE_ID_YEARLY":  "pri_test_year",
	}
}

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

func TestEC27_LoadConfig_RejectsInvalid(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		value  string
		remove bool
	}{
		{name: "jwt_secret_missing", key: "MOADM_JWT_SECRET", remove: true},
		{name: "key_secret_missing", key: "MOADM_KEY_ENCRYPTION_SECRET", remove: true},
		{name: "jwt_secret_31_bytes", key: "MOADM_JWT_SECRET", value: strings.Repeat("j", 31)},
		{name: "key_secret_31_bytes", key: "MOADM_KEY_ENCRYPTION_SECRET", value: strings.Repeat("k", 31)},
		{name: "secrets_equal", key: "MOADM_KEY_ENCRYPTION_SECRET", value: strings.Repeat("j", 40)},
		{name: "jwt_secret_change_me", key: "MOADM_JWT_SECRET", value: "CHANGE_ME_" + strings.Repeat("j", 40)},
		{name: "key_secret_change_me", key: "MOADM_KEY_ENCRYPTION_SECRET", value: "CHANGE_ME_" + strings.Repeat("k", 40)},
		{name: "base_url_not_http", key: "MOADM_PUBLIC_BASE_URL", value: "ftp://kit.example.com"},
		{name: "base_url_not_url", key: "MOADM_PUBLIC_BASE_URL", value: "kit.example.com"},
		{name: "base_url_userinfo", key: "MOADM_PUBLIC_BASE_URL", value: "https://user:pass@kit.example.com"},
		{name: "base_url_query", key: "MOADM_PUBLIC_BASE_URL", value: "https://kit.example.com?a=1"},
		{name: "base_url_fragment", key: "MOADM_PUBLIC_BASE_URL", value: "https://kit.example.com#top"},
		{name: "base_url_quote", key: "MOADM_PUBLIC_BASE_URL", value: "https://kit.example.com/a'b"},
		{name: "base_url_space", key: "MOADM_PUBLIC_BASE_URL", value: "https://kit.example.com/a b"},
		{name: "port_zero", key: "MOADM_PORT", value: "0"},
		{name: "port_65536", key: "MOADM_PORT", value: "65536"},
		{name: "cors_wildcard", key: "MOADM_CORS_ALLOWED_ORIGINS", value: "*"},
		{name: "cors_wildcard_in_list", key: "MOADM_CORS_ALLOWED_ORIGINS", value: "https://app.example.com,*"},
	}

	t.Run("baseline_env_is_valid", func(t *testing.T) {
		if _, err := app.LoadConfig(lookupFrom(validEnv())); err != nil {
			t.Fatalf("LoadConfig(valid env) error = %v, want nil", err)
		}
	})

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
