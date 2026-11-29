package app_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func TestLoadConfig_QS4_BaseURLErrorHidesUsernameToken(t *testing.T) {
	vars := map[string]string{
		"PADDLE_API_KEY":           "k",
		"PADDLE_ALLOWED_PRICE_IDS": "pri_a",
		"PADDLE_BASE_URL":          "ftp://sk_live_token_value@paddle.example.org",
	}
	_, err := app.LoadConfig(func(k string) string { return vars[k] })
	if err == nil {
		t.Fatal("LoadConfig error = nil, want failure")
	}
	if strings.Contains(err.Error(), "sk_live_token_value") {
		t.Errorf("error %q leaks the URL username", err.Error())
	}
	if !strings.Contains(err.Error(), "paddle.example.org") {
		t.Errorf("error %q does not show the host", err.Error())
	}
}
