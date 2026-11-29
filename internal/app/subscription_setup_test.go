package app_test

import (
	"context"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

const (
	envPaddleKey     = "MOADM_PADDLE_API_KEY"
	envPaddleHookKey = "MOADM_PADDLE_WEBHOOK_SECRET"
	envMonthlyPrice  = "MOADM_PADDLE_PRICE_ID_MONTHLY"
	envYearlyPrice   = "MOADM_PADDLE_PRICE_ID_YEARLY"
	envPaddleBaseURL = "MOADM_PADDLE_BASE_URL"
	envAllowedPrices = "MOADM_PADDLE_ALLOWED_PRICE_IDS"
)

// subscriptionEnv is the dev baseline environment with the subscription feature on. It keeps its own values, so later changes to validEnv do not matter.
func subscriptionEnv() map[string]string {
	env := validEnv()
	env[envPaddleKey] = "cfg-paddle-key-valid-11"
	env[envPaddleHookKey] = "cfg-paddle-hook-valid-22-0123456789abcdef"
	env[envMonthlyPrice] = "pri_cfg_month_33"
	env[envYearlyPrice] = "pri_cfg_year_44"
	env[envAllowedPrices] = "pri_cfg_month_33,pri_cfg_year_44"
	delete(env, envPaddleBaseURL)
	return env
}

func TestSubAC15_Migration_UpgradeFromV1(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "moadm.db")
	v1, err := fs.ReadFile(app.EmbeddedMigrations(), "0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	db, err := app.OpenDatabase(ctx, path, fstest.MapFS{"0001_init.sql": &fstest.MapFile{Data: v1}})
	if err != nil {
		t.Fatalf("OpenDatabase(0001 only): %v", err)
	}
	if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`,
		"00000000-0000-4000-8000-000000000001", "upgrade@example.com", "hash", "2026-01-01T00:00:00.000Z"); err != nil {
		_ = db.Close()
		t.Fatalf("insert account: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 db: %v", err)
	}

	db2, err := app.OpenDatabase(ctx, path, app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase(all migrations): %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	rows, err := db2.Query(`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	defer rows.Close()
	var versions []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan schema_migrations: %v", err)
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate schema_migrations: %v", err)
	}
	if !slices.Equal(versions, []int{1, 2, 3, 4, 5}) {
		t.Errorf("schema_migrations = %v, want [1 2 3 4 5]", versions)
	}
	for _, table := range []string{"subscriptions", "subscription_webhook_events"} {
		if n := countRows(t, db2, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table); n != 1 {
			t.Errorf("table %s count = %d, want 1", table, n)
		}
	}
	if n := countRows(t, db2, `SELECT COUNT(*) FROM accounts WHERE email = ?`, "upgrade@example.com"); n != 1 {
		t.Errorf("existing account rows = %d, want 1", n)
	}
}

func TestSubAC16_CORS_PreflightAllowsPatch(t *testing.T) {
	e := newEnv(t, withSubscription(), withCORS(allowedOrigin))
	r := e.do(http.MethodOptions, subscriptionPath, "", nil,
		"Origin", allowedOrigin,
		"Access-Control-Request-Method", http.MethodPatch,
		"Access-Control-Request-Headers", "Authorization, Content-Type")
	if r.Code != http.StatusNoContent {
		t.Errorf("preflight status = %d, want 204", r.Code)
	}
	if got := r.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
	}
	if got := r.Header.Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, PATCH, DELETE" {
		t.Errorf("Access-Control-Allow-Methods = %q, want \"GET, POST, PUT, PATCH, DELETE\"", got)
	}
}

func TestSubEC21_CORS_OtherOriginGetsNoGrant(t *testing.T) {
	e := newEnv(t, withSubscription(), withCORS(allowedOrigin))
	const evil = "https://evil.example.com"
	cases := map[string]*response{
		"other_origin_preflight": e.do(http.MethodOptions, subscriptionPath, "", nil, "Origin", evil, "Access-Control-Request-Method", http.MethodPatch),
		"other_origin_plans":     e.do(http.MethodGet, "/v1/plans", "", nil, "Origin", evil),
		"no_origin_plans":        e.do(http.MethodGet, "/v1/plans", "", nil),
		"other_origin_webhook":   e.do(http.MethodPost, webhookPath, "", `{}`, "Origin", evil),
	}
	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			for _, h := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods"} {
				if got := r.Header.Get(h); got != "" {
					t.Errorf("%s = %q, want none", h, got)
				}
			}
		})
	}
}

func TestSubEC24_LoadConfig_RejectsInvalidPaddleSettings(t *testing.T) {
	t.Run("valid_env_loads_trimmed_values", func(t *testing.T) {
		env := subscriptionEnv()
		env[envPaddleKey] = "  cfg-paddle-key-valid-11  "
		env[envMonthlyPrice] = " pri_cfg_month_33 "
		env[envPaddleBaseURL] = " https://sandbox-api.paddle.com "
		cfg, err := app.LoadConfig(lookupFrom(env))
		if err != nil {
			t.Fatalf("LoadConfig(valid Paddle env) error = %v, want nil", err)
		}
		if !cfg.SubscriptionEnabled() {
			t.Errorf("SubscriptionEnabled = false with %s and %s set, want true", envMonthlyPrice, envYearlyPrice)
		}
		if cfg.PaddleAPIKey != "cfg-paddle-key-valid-11" || cfg.PaddleWebhookSecret != "cfg-paddle-hook-valid-22-0123456789abcdef" ||
			cfg.PaddlePriceIDMonthly != "pri_cfg_month_33" || cfg.PaddlePriceIDYearly != "pri_cfg_year_44" ||
			cfg.PaddleAPIBaseURL() != "https://sandbox-api.paddle.com" {
			t.Errorf("Paddle config = %q %q %q %q %q, want the trimmed values", cfg.PaddleAPIKey, cfg.PaddleWebhookSecret,
				cfg.PaddlePriceIDMonthly, cfg.PaddlePriceIDYearly, cfg.PaddleAPIBaseURL())
		}
	})

	disabled := map[string]func(map[string]string){
		"price_ids_missing": func(env map[string]string) { delete(env, envMonthlyPrice); delete(env, envYearlyPrice) },
		"price_ids_blank":   func(env map[string]string) { env[envMonthlyPrice], env[envYearlyPrice] = "   ", " " },
		"no_paddle_values": func(env map[string]string) {
			for _, k := range []string{envPaddleKey, envPaddleHookKey, envMonthlyPrice, envYearlyPrice, envAllowedPrices} {
				delete(env, k)
			}
		},
		"payment_only": func(env map[string]string) {
			delete(env, envMonthlyPrice)
			delete(env, envYearlyPrice)
			env[envPaddleBaseURL] = "https://paddle-base.example.com/v1"
		},
		"other_values_invalid": func(env map[string]string) {
			delete(env, envMonthlyPrice)
			delete(env, envYearlyPrice)
			delete(env, envPaddleHookKey)
			delete(env, envPaddleKey)
			env[envPaddleBaseURL] = "https://paddle-base.example.com/v1"
		},
	}
	for name, mutate := range disabled {
		t.Run("without_price_ids_skips_checks_"+name, func(t *testing.T) {
			env := subscriptionEnv()
			mutate(env)
			cfg, err := app.LoadConfig(lookupFrom(env))
			if err != nil {
				t.Fatalf("LoadConfig(no price IDs) error = %v, want nil", err)
			}
			if cfg.SubscriptionEnabled() {
				t.Errorf("SubscriptionEnabled = true without %s and %s, want false", envMonthlyPrice, envYearlyPrice)
			}
		})
	}

	accepted := map[string]string{
		"absent":             "",
		"https_root_path":    "https://sandbox-api.paddle.com/",
		"http_localhost":     "http://localhost:9090",
		"http_loopback_ipv4": "http://127.0.0.1:9090",
		"http_loopback_ipv6": "http://[::1]:9090",
	}
	for name, base := range accepted {
		t.Run("accepts_base_url_"+name, func(t *testing.T) {
			env := subscriptionEnv()
			if base != "" {
				env[envPaddleBaseURL] = base
			}
			if _, err := app.LoadConfig(lookupFrom(env)); err != nil {
				t.Errorf("LoadConfig(%s=%q) error = %v, want nil", envPaddleBaseURL, base, err)
			}
		})
	}

	cases := []struct {
		name   string
		key    string
		value  string
		remove bool
		named  []string
	}{
		{name: "api_key_missing", key: envPaddleKey, remove: true},
		{name: "api_key_blank", key: envPaddleKey, value: "   "},
		{name: "api_key_change_me", key: envPaddleKey, value: "CHANGE_ME_keymarker_a1"},
		{name: "webhook_secret_missing", key: envPaddleHookKey, remove: true},
		{name: "webhook_secret_blank", key: envPaddleHookKey, value: "   "},
		{name: "webhook_secret_change_me", key: envPaddleHookKey, value: "CHANGE_ME_hookmarker_b2_0123456789abcdef"},
		{name: "webhook_secret_31_bytes", key: envPaddleHookKey, value: strings.Repeat("h", 31)},
		{name: "monthly_price_change_me", key: envMonthlyPrice, value: "CHANGE_ME_monthmarker_c3"},
		{name: "yearly_price_change_me", key: envYearlyPrice, value: "CHANGE_ME_yearmarker_d4"},
		{name: "same_price_ids", key: envYearlyPrice, value: "pri_cfg_month_33", named: []string{envMonthlyPrice, envYearlyPrice}},
		{name: "same_price_ids_after_trim", key: envYearlyPrice, value: "  pri_cfg_month_33 ", named: []string{envMonthlyPrice, envYearlyPrice}},
		{name: "base_url_path", key: envPaddleBaseURL, value: "https://paddle-base.example.com/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := subscriptionEnv()
			if tc.remove {
				delete(env, tc.key)
			} else {
				env[tc.key] = tc.value
			}
			_, err := app.LoadConfig(lookupFrom(env))
			if err == nil {
				t.Fatalf("LoadConfig accepted %s=%q", tc.key, tc.value)
			}
			named := tc.named
			if named == nil {
				named = []string{tc.key}
			}
			if !slices.ContainsFunc(named, func(n string) bool { return strings.Contains(err.Error(), n) }) {
				t.Errorf("error %q names none of %v", err, named)
			}
			if v := strings.TrimSpace(tc.value); v != "" && strings.Contains(err.Error(), v) {
				t.Errorf("error %q contains the value", err)
			}
		})
	}
}

func TestSubEC24_NewHandler_RejectsInvalidPaddleSettings(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*app.Config)
		named  []string
	}{
		{"same_price_ids", func(c *app.Config) { c.PaddlePriceIDYearly = c.PaddlePriceIDMonthly }, []string{"PaddlePriceID", "MOADM_PADDLE_PRICE_ID"}},
		{"payment_off_without_webhook_secret", func(c *app.Config) { c.PaddleWebhookSecret = "" }, []string{"payments are off"}},
		{"payment_off_without_api_key", func(c *app.Config) { c.PaddleAPIKey = "" }, []string{"payments are off"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			cfg := e.cfg
			tc.mutate(&cfg)
			msg, panicked := panicMessage(func() { app.NewHandler(cfg, e.db, e.opts) })
			if !panicked {
				t.Fatal("NewHandler accepted the Paddle settings, want a panic")
			}
			if !slices.ContainsFunc(tc.named, func(n string) bool { return strings.Contains(msg, n) }) {
				t.Errorf("panic %q names none of %v", msg, tc.named)
			}
			for _, value := range []string{testPaddleAPIKey, testPaddleWebhookSecret, testMonthlyPrice, testYearlyPrice} {
				if strings.Contains(msg, value) {
					t.Errorf("panic %q contains a configured value", msg)
				}
			}
		})
	}
}

// One price ID is a valid setup: the plan then sells a single billing interval.
func TestSubEC24_LoadConfig_AcceptsOnePriceID(t *testing.T) {
	cases := map[string]struct {
		mutate  func(env map[string]string)
		monthly string
		yearly  string
	}{
		"monthly_only":              {func(env map[string]string) { delete(env, envYearlyPrice) }, "pri_cfg_month_33", ""},
		"monthly_only_yearly_blank": {func(env map[string]string) { env[envYearlyPrice] = "  " }, "pri_cfg_month_33", ""},
		"yearly_only":               {func(env map[string]string) { delete(env, envMonthlyPrice) }, "", "pri_cfg_year_44"},
		"yearly_only_monthly_blank": {func(env map[string]string) { env[envMonthlyPrice] = "  " }, "", "pri_cfg_year_44"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := subscriptionEnv()
			tc.mutate(env)
			cfg, err := app.LoadConfig(lookupFrom(env))
			if err != nil {
				t.Fatalf("LoadConfig(one price) error = %v, want nil", err)
			}
			if !cfg.SubscriptionEnabled() || cfg.PaddlePriceIDMonthly != tc.monthly || cfg.PaddlePriceIDYearly != tc.yearly {
				t.Errorf("enabled=%v monthly=%q yearly=%q, want enabled with monthly=%q yearly=%q",
					cfg.SubscriptionEnabled(), cfg.PaddlePriceIDMonthly, cfg.PaddlePriceIDYearly, tc.monthly, tc.yearly)
			}
		})
	}
}

// With one price the other checks still apply: the API key, the webhook secret, and a real (non placeholder) price ID.
func TestSubEC24_LoadConfig_OnePriceIDStillNeedsTheRest(t *testing.T) {
	cases := map[string]func(env map[string]string){
		"no_api_key":        func(env map[string]string) { delete(env, envYearlyPrice); delete(env, envPaddleKey) },
		"no_webhook_secret": func(env map[string]string) { delete(env, envYearlyPrice); delete(env, envPaddleHookKey) },
		"placeholder_price": func(env map[string]string) {
			delete(env, envYearlyPrice)
			env[envMonthlyPrice] = "CHANGE_ME_monthmarker_c3"
		},
		"placeholder_yearly": func(env map[string]string) {
			delete(env, envMonthlyPrice)
			env[envYearlyPrice] = "CHANGE_ME_yearmarker_d4"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			env := subscriptionEnv()
			mutate(env)
			if _, err := app.LoadConfig(lookupFrom(env)); err == nil {
				t.Fatal("LoadConfig accepted the settings, want an error")
			}
		})
	}
}
