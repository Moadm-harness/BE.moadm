package app_test

import (
	"net/http"
	"testing"
)

func TestI01_MCP_DisabledHasNoRetryAfter(t *testing.T) {
	e := newEnv(t)
	r := e.do(http.MethodPost, "/mcp", "", "{}")
	expectError(t, r, http.StatusServiceUnavailable, "SAASINFO_DISABLED")
	if got := r.Header.Get("Retry-After"); got != "" {
		t.Errorf("Retry-After = %q, want empty for a disabled feature", got)
	}
}
