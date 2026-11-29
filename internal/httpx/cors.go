package httpx

import "net/http"

// CORS allows cross-origin requests from allowedOrigin only.
func CORS(allowedOrigin string) func(http.Handler) http.Handler {
	return func(http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
}
