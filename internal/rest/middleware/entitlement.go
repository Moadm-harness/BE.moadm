package middleware

import (
	"context"
	"log/slog"
	"net/http"
)

// EntitlementChecker returns the product codes an account may use.
type EntitlementChecker interface {
	EntitledProducts(ctx context.Context, accountID string) ([]string, error)
}

// RequireEntitlement lets a request through only when the authenticated account may use product.
func RequireEntitlement(c EntitlementChecker, product string, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	}
}
