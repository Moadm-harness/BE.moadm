package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// KeyAuthenticator checks an account key and returns the account that owns it.
type KeyAuthenticator interface {
	AuthenticateKey(ctx context.Context, key string) (string, error)
}

// RequireAccountKey lets a request through only with a valid "Bearer mk_..." header.
func RequireAccountKey(auth KeyAuthenticator, log *slog.Logger) func(http.Handler) http.Handler {
	return requireBearer(auth.AuthenticateKey, usecase.ErrInvalidAccountKey, log)
}
