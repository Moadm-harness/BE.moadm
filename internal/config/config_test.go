package config_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/config"
)

func validEnv() map[string]string {
	return map[string]string{
		"JWT_SECRET":              strings.Repeat("s", 32),
		"FRONTEND_URL":            "http://localhost:3000",
		"MAILER":                  "log",
		"PADDLE_API_KEY":          "test-key",
		"PADDLE_WEBHOOK_SECRET":   "test-webhook-secret",
		"PADDLE_PRICE_ID_MONTHLY": "pri_month",
		"PADDLE_PRICE_ID_YEARLY":  "pri_year",
	}
}

func load(env map[string]string) (*config.Config, error) {
	return config.Load(func(key string) string { return env[key] })
}

func TestAC15_LoadDefaultsAndStartupValidation(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		cfg, err := load(validEnv())
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg == nil {
			t.Fatal("Load returned nil config")
		}
		if cfg.Port != "8080" {
			t.Errorf("Port = %q, want 8080", cfg.Port)
		}
		if cfg.DatabasePath != "./moadm.db" {
			t.Errorf("DatabasePath = %q, want ./moadm.db", cfg.DatabasePath)
		}
	})

	rejected := []struct {
		name string
		edit func(map[string]string)
	}{
		{"empty JWT_SECRET", func(e map[string]string) { e["JWT_SECRET"] = "" }},
		{"JWT_SECRET shorter than 32 bytes", func(e map[string]string) { e["JWT_SECRET"] = strings.Repeat("s", 31) }},
		{"empty PADDLE_API_KEY", func(e map[string]string) { e["PADDLE_API_KEY"] = "" }},
		{"empty PADDLE_WEBHOOK_SECRET", func(e map[string]string) { e["PADDLE_WEBHOOK_SECRET"] = "" }},
		{"same monthly and yearly price ID", func(e map[string]string) { e["PADDLE_PRICE_ID_YEARLY"] = "pri_month" }},
		{"missing MAILER", func(e map[string]string) { delete(e, "MAILER") }},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			tc.edit(env)
			if _, err := load(env); err == nil {
				t.Fatal("Load error = nil, want an error so the server does not start")
			}
		})
	}
}

func TestAC16_LoadComputesCORSOrigin(t *testing.T) {
	cases := []struct {
		frontendURL string
		want        string
	}{
		{"http://localhost:3000", "http://localhost:3000"},
		{"http://localhost:3000/", "http://localhost:3000"},
		{"https://App.Example.com:443/app/", "https://app.example.com"},
		{"http://localhost:80", "http://localhost"},
	}
	for _, tc := range cases {
		t.Run(tc.frontendURL, func(t *testing.T) {
			env := validEnv()
			env["FRONTEND_URL"] = tc.frontendURL
			cfg, err := load(env)
			if err != nil || cfg == nil {
				t.Fatalf("Load = %v, %v", cfg, err)
			}
			if cfg.CORSOrigin != tc.want {
				t.Errorf("CORSOrigin = %q, want %q", cfg.CORSOrigin, tc.want)
			}
		})
	}

	for _, bad := range []string{"ftp://localhost:3000", "http://localhost:3000/?a=1", "http://user@localhost:3000", "http:///path"} {
		t.Run("reject "+bad, func(t *testing.T) {
			env := validEnv()
			env["FRONTEND_URL"] = bad
			if _, err := load(env); err == nil {
				t.Fatal("Load error = nil, want an error for an invalid FRONTEND_URL")
			}
		})
	}
}

func TestAC01_LoadKeepsFrontendURLPathForMailLink(t *testing.T) {
	env := validEnv()
	env["FRONTEND_URL"] = "https://app.example.com/base/"
	cfg, err := load(env)
	if err != nil || cfg == nil {
		t.Fatalf("Load = %v, %v", cfg, err)
	}
	if cfg.FrontendURL != "https://app.example.com/base" {
		t.Errorf("FrontendURL = %q, want https://app.example.com/base", cfg.FrontendURL)
	}
}
