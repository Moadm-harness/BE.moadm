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
		"MOADM_FE_BASE_URL":           "https://app.example.com",
		"MOADM_MAIL_DRIVER":           "resend",
		"MOADM_RESEND_API_KEY":        "re_test_key",
		"MOADM_RESEND_FROM":           "Moadm <no-reply@example.com>",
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
		{name: "fe_url_missing", key: "MOADM_FE_BASE_URL", remove: true},
		{name: "fe_url_not_http", key: "MOADM_FE_BASE_URL", value: "ftp://app.example.com"},
		{name: "fe_url_query", key: "MOADM_FE_BASE_URL", value: "https://app.example.com?a=1"},
		{name: "mail_driver_missing", key: "MOADM_MAIL_DRIVER", remove: true},
		{name: "mail_driver_unknown", key: "MOADM_MAIL_DRIVER", value: "sendmail"},
		{name: "resend_key_missing", key: "MOADM_RESEND_API_KEY", remove: true},
		{name: "resend_from_missing", key: "MOADM_RESEND_FROM", remove: true},
		{name: "resend_from_not_address", key: "MOADM_RESEND_FROM", value: "not-an-address"},
		// Why: the log driver prints verification links, so a public server must not use it.
		{name: "log_driver_on_public_url", key: "MOADM_MAIL_DRIVER", value: "log"},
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

func TestLoadConfig_MailSettings(t *testing.T) {
	t.Run("log_driver_on_localhost", func(t *testing.T) {
		env := validEnv()
		env["MOADM_MAIL_DRIVER"] = "log"
		env["MOADM_PUBLIC_BASE_URL"] = "http://localhost:8080"
		if _, err := app.LoadConfig(lookupFrom(env)); err != nil {
			t.Fatalf("LoadConfig error = %v, want nil", err)
		}
	})
	t.Run("fe_url_trailing_slash_is_trimmed", func(t *testing.T) {
		env := validEnv()
		env["MOADM_FE_BASE_URL"] = "https://app.example.com/"
		cfg, err := app.LoadConfig(lookupFrom(env))
		if err != nil {
			t.Fatalf("LoadConfig error = %v", err)
		}
		if cfg.FEBaseURL != "https://app.example.com" {
			t.Errorf("FEBaseURL = %q, want no trailing slash", cfg.FEBaseURL)
		}
	})
	t.Run("resend_values_are_read", func(t *testing.T) {
		cfg, err := app.LoadConfig(lookupFrom(validEnv()))
		if err != nil {
			t.Fatalf("LoadConfig error = %v", err)
		}
		if cfg.MailDriver != "resend" || cfg.ResendAPIKey != "re_test_key" || cfg.ResendFrom != "Moadm <no-reply@example.com>" {
			t.Errorf("mail config = %q %q %q", cfg.MailDriver, cfg.ResendAPIKey, cfg.ResendFrom)
		}
	})
}
