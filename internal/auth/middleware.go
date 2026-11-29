package auth

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// RequireSubscription lets a request through only when the account set by RequireAccountKey
// is linked to a Paddle subscription that verifier allows.
func RequireSubscription(subs SubscriptionStore, verifier *Verifier, log *slog.Logger) func(http.Handler) http.Handler {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			accountID := httpx.AccountID(ctx)
			if accountID == "" {
				httpx.RespondError(w, r, log, usecase.ErrInvalidAccountKey)
				return
			}
			sub, err := subs.SubscriptionForAccount(ctx, accountID)
			if errors.Is(err, ErrNoSubscription) {
				httpx.RespondError(w, r, log, httpx.ErrSubscriptionRequired)
				return
			}
			if err != nil {
				if ctx.Err() == nil {
					httpx.RespondError(w, r, log, err)
				}
				return
			}
			switch verifier.Check(ctx, sub) {
			case DecisionAllow:
				next.ServeHTTP(w, r)
			case DecisionDeny:
				httpx.RespondError(w, r, log, httpx.ErrSubscriptionRequired)
			default:
				if ctx.Err() != nil {
					return
				}
				httpx.RespondError(w, r, log, httpx.ErrSubscriptionCheckUnavailable)
			}
		})
	}
}
