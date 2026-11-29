package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// AdminAuthorizer reports whether an account is an operator.
type AdminAuthorizer interface {
	IsAdmin(ctx context.Context, accountID string) (bool, error)
}

// RequireAdmin lets a request through only for an operator. It must run after RequireJWT.
func RequireAdmin(auth AdminAuthorizer, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admin, err := auth.IsAdmin(r.Context(), httpx.AccountID(r.Context()))
			if err != nil {
				httpx.RespondError(w, r, log, err)
				return
			}
			if !admin {
				httpx.RespondError(w, r, log, usecase.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
