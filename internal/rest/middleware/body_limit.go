package middleware

import "net/http"

// BodyLimit makes reads past limit bytes fail with *http.MaxBytesError.
func BodyLimit(limit int64) func(http.Handler) http.Handler {
	return BodyLimitFunc(func(*http.Request) int64 { return limit })
}

// BodyLimitFunc is BodyLimit with a limit chosen per request.
func BodyLimitFunc(limitFor func(*http.Request) int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limitFor(r))
			}
			next.ServeHTTP(w, r)
		})
	}
}
