package middleware

import (
	"net/http"
	"strings"
)

const (
	remotePathPrefix = "/v1/remote/"
	mcpPath          = "/vault/mcp"
	allowedMethods   = "GET, POST, PUT, PATCH, DELETE"
	allowedHeaders   = "Authorization, Content-Type"
	preflightMaxAge  = "600"
)

// CORS lets browsers on the given origins call the API. With no origins it does nothing.
func CORS(origins []string) func(http.Handler) http.Handler {
	if len(origins) == 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
			// Why: AI tools call the remote API and /vault/mcp with an account key, so browsers get no CORS grant for them.
			if !strings.HasPrefix(r.URL.Path, remotePathPrefix) && r.URL.Path != mcpPath {
				h := w.Header()
				h.Add("Vary", "Origin")
				if origin := r.Header.Get("Origin"); allowed[origin] {
					h.Set("Access-Control-Allow-Origin", origin)
					if preflight {
						h.Set("Access-Control-Allow-Methods", allowedMethods)
						h.Set("Access-Control-Allow-Headers", allowedHeaders)
						h.Set("Access-Control-Max-Age", preflightMaxAge)
					}
				}
			}
			if preflight {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
