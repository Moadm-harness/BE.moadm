package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// KeyAuthenticator checks an account key and returns the account that owns it.
type KeyAuthenticator interface {
	AuthenticateKey(ctx context.Context, key string) (string, error)
}

// RequireAccountKey lets a request through only with a valid "Bearer mk_..." header.
func RequireAccountKey(auth KeyAuthenticator, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearerToken(r)
			if !ok {
				httpx.RespondError(w, r, log, usecase.ErrInvalidAccountKey)
				return
			}
			id, err := auth.AuthenticateKey(r.Context(), raw)
			if err != nil {
				httpx.RespondError(w, r, log, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(httpx.WithAccountID(r.Context(), id)))
		})
	}
}
