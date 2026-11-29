package subscription

import (
	"context"
	"net/http"
)

// EntitlementChecker returns the product codes a user may use.
type EntitlementChecker interface {
	EntitledProducts(ctx context.Context, userID string) ([]string, error)
}

// EntitledProducts returns the product codes of the valid subscription of the user.
func (s *Service) EntitledProducts(ctx context.Context, userID string) ([]string, error) {
	return nil, nil
}

// RequireEntitlement lets the request through only when the user may use product.
func RequireEntitlement(c EntitlementChecker, product string) func(http.Handler) http.Handler {
	return func(http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
}
