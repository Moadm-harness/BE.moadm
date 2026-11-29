package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// EntitlementChecker returns the product codes an account may use.
type EntitlementChecker interface {
	EntitledProducts(ctx context.Context, accountID string) ([]string, error)
}

// RequireEntitlement lets a request through only when the authenticated account may use product.
// Why: a failed lookup answers 500 instead of letting the request through, so an outage never grants access.
func RequireEntitlement(c EntitlementChecker, product string, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := httpx.AccountID(r.Context())
			if id == "" {
				httpx.RespondError(w, r, log, usecase.ErrUnauthorized)
				return
			}
			products, err := c.EntitledProducts(r.Context(), id)
			if err != nil {
				httpx.RespondError(w, r, log, err)
				return
			}
			if !slices.Contains(products, product) {
				httpx.RespondError(w, r, log, usecase.ErrSubscriptionRequired)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
