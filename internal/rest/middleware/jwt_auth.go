package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// TokenAuthenticator checks an access token and returns its account ID.
type TokenAuthenticator interface {
	Authenticate(ctx context.Context, token string) (string, error)
}

// RequireJWT lets a request through only with a valid "Bearer <JWT>" header.
func RequireJWT(auth TokenAuthenticator, log *slog.Logger) func(http.Handler) http.Handler {
	return requireBearer(auth.Authenticate, usecase.ErrUnauthorized, log)
}

// Why: JWT and account-key auth differ only in the authenticator and the error for a missing Bearer header.
func requireBearer(authenticate func(ctx context.Context, raw string) (string, error), missing error, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearerToken(r)
			if !ok {
				httpx.RespondError(w, r, log, missing)
				return
			}
			id, err := authenticate(r.Context(), raw)
			if err != nil {
				httpx.RespondError(w, r, log, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(httpx.WithAccountID(r.Context(), id)))
		})
	}
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, raw, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	raw = strings.TrimSpace(raw)
	return raw, ok && strings.EqualFold(scheme, httpx.BearerScheme) && raw != ""
}
