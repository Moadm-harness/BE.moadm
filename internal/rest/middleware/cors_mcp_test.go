package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
)

func TestRule_CORS_MCPExcluded(t *testing.T) {
	const origin = "https://app.example.com"
	h := middleware.CORS([]string{origin})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	preflight := map[string]string{
		"Access-Control-Request-Method":  http.MethodPost,
		"Access-Control-Request-Headers": "Authorization, Content-Type",
	}

	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		grant   bool
	}{
		{"preflight", http.MethodOptions, "/vault/mcp", preflight, false},
		{"actual_post", http.MethodPost, "/vault/mcp", nil, false},
		// Only the exact /vault/mcp path is excluded; a longer path keeps the normal CORS grant.
		{"mcpfoo_not_excluded", http.MethodPost, "/vault/mcpfoo", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Origin", origin)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if tc.grant {
				if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
					t.Errorf("Access-Control-Allow-Origin = %q on %s, want %q", got, tc.path, origin)
				}
				return
			}
			for _, name := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers"} {
				if got := rec.Header().Get(name); got != "" {
					t.Errorf("%s = %q on %s, want no CORS grant", name, got, tc.path)
				}
			}
		})
	}
}
