package middleware

import (
	"context"
	"log/slog"
	"net/http"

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
