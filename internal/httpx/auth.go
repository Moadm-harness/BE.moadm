package httpx

import (
	"context"
	"net/http"
)

// RequireAuth rejects requests without a valid Bearer access token.
func RequireAuth(verify func(token string) (userID string, err error)) func(http.Handler) http.Handler {
	return func(http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
}

// WithUserID returns a context that carries the authenticated user ID.
func WithUserID(ctx context.Context, userID string) context.Context {
	return ctx
}

// UserID returns the authenticated user ID from ctx.
func UserID(ctx context.Context) (string, bool) {
	return "", false
}
