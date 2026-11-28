package auth

import (
	"errors"
	"log/slog"
	"net/http"
)

const retryAfterSeconds = "60"

var (
	bodyUnauthorized = []byte(`{"error":"unauthorized"}` + "\n")
	bodyForbidden    = []byte(`{"error":"subscription required"}` + "\n")
	bodyUnavailable  = []byte(`{"error":"subscription check unavailable"}` + "\n")
	bodyInternal     = []byte(`{"error":"internal error"}` + "\n")
)

// Middleware authenticates the Bearer API key and requires an allowed Paddle subscription before calling next.
// Every 401 has the same body so callers cannot tell a malformed key from an unknown or revoked one.
func Middleware(keys KeyStore, verifier *Verifier, logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			key, ok := ParseBearer(r.Header)
			if !ok {
				unauthorized(w)
				return
			}
			sub, err := keys.SubscriptionForKey(ctx, Hash(key))
			if errors.Is(err, ErrKeyNotFound) {
				unauthorized(w)
				return
			}
			if err != nil {
				if ctx.Err() == nil {
					logger.ErrorContext(ctx, "api key lookup failed", "error", err)
					writeJSON(w, http.StatusInternalServerError, bodyInternal)
				}
				return
			}
			switch verifier.Check(ctx, sub) {
			case DecisionAllow:
				next.ServeHTTP(w, r)
			case DecisionDeny:
				writeJSON(w, http.StatusForbidden, bodyForbidden)
			default:
				if ctx.Err() != nil {
					return
				}
				w.Header().Set("Retry-After", retryAfterSeconds)
				writeJSON(w, http.StatusServiceUnavailable, bodyUnavailable)
			}
		})
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeJSON(w, http.StatusUnauthorized, bodyUnauthorized)
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
