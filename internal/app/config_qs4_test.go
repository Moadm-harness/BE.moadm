package app_test

import (
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func TestLoadConfig_QS4_BaseURLErrorHidesUserinfo(t *testing.T) {
	cases := map[string]string{
		"bad scheme":   "ftp://user:s3cr3t-pass@paddle.example.org",
		"parse failed": "http://user:s3cr3t-pass@[::1",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			vars := map[string]string{"PADDLE_API_KEY": "k", "PADDLE_ALLOWED_PRICE_IDS": "pri_a", "PADDLE_BASE_URL": raw}
			_, err := app.LoadConfig(func(k string) string { return vars[k] })
			if err == nil {
				t.Fatal("LoadConfig error = nil, want failure")
			}
			if !strings.Contains(err.Error(), "PADDLE_BASE_URL") {
				t.Errorf("error %q does not name PADDLE_BASE_URL", err.Error())
			}
			if strings.Contains(err.Error(), "s3cr3t-pass") {
				t.Errorf("error %q leaks the URL password", err.Error())
			}
		})
	}
}
