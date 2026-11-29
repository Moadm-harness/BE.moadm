package config

import (
	"strings"
	"testing"
)

func baseEnv() map[string]string {
	return map[string]string{
		"SAFEINFRA_ENV":            "prod",
		"PUBLIC_BASE_URL":          "https://api.example.com",
		"FE_BASE_URL":              "https://app.example.com",
		"JWT_SECRET":               strings.Repeat("j", 32),
		"CREDENTIAL_MASTER_KEY":    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"PADDLE_API_KEY":           "pdl_test_key",
		"PADDLE_ALLOWED_PRICE_IDS": "pri_test",
	}
}

func load(env map[string]string) (Config, error) {
	return Load(func(k string) string { return env[k] })
}

func TestLoadResend(t *testing.T) {
	env := baseEnv()
	env["MAIL_DRIVER"] = "resend"
	env["RESEND_API_KEY"] = " re_key "
	env["RESEND_FROM"] = "Moadm <no-reply@example.com>"

	cfg, err := load(env)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Resend.APIKey != "re_key" || cfg.Resend.From != "Moadm <no-reply@example.com>" {
		t.Errorf("Resend = %+v", cfg.Resend)
	}
}

func TestLoadResendErrors(t *testing.T) {
	cases := []struct {
		name    string
		key     string
		from    string
		wantErr string
	}{
		{"missing key", "", "no-reply@example.com", "RESEND_API_KEY is required"},
		{"bad from", "re_key", "not-an-address", "RESEND_FROM must be a mail address"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv()
			env["MAIL_DRIVER"] = "resend"
			env["RESEND_API_KEY"] = tc.key
			env["RESEND_FROM"] = tc.from
			_, err := load(env)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestLoadUnknownMailDriver(t *testing.T) {
	env := baseEnv()
	env["MAIL_DRIVER"] = "sendmail"
	_, err := load(env)
	if err == nil || !strings.Contains(err.Error(), "MAIL_DRIVER must be smtp, resend or log") {
		t.Fatalf("err = %v", err)
	}
}
