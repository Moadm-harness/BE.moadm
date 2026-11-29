package subscription

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

// EntitlementChecker returns the product codes a user may use.
type EntitlementChecker interface {
	EntitledProducts(ctx context.Context, userID string) ([]string, error)
}

// EntitledProducts returns the product codes of the valid subscription of the user.
func (s *Service) EntitledProducts(ctx context.Context, userID string) ([]string, error) {
	current, err := findValid(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return []string{}, nil
	}
	return s.catalog.products(current.PlanCode), nil
}

// RequireEntitlement lets the request through only when the user may use product.
func RequireEntitlement(c EntitlementChecker, product string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, ok := httpx.UserID(r.Context())
			if !ok {
				httpx.WriteError(w, httpx.ErrUnauthorized, errorMappings)
				return
			}
			products, err := c.EntitledProducts(r.Context(), userID)
			if err != nil {
				// Why: a failed lookup must block access; nil mappings make every error 500 INTERNAL.
				httpx.WriteError(w, fmt.Errorf("check entitlement: %w", err), nil)
				return
			}
			if !slices.Contains(products, product) {
				httpx.WriteError(w, ErrSubscriptionRequired, errorMappings)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
