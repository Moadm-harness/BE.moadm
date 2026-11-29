package main

import (
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/config"
	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/mailer"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/subscription"
)

type deps struct {
	Config  *config.Config
	DB      *db.DB
	Now     func() time.Time
	Mailer  mailer.Mailer
	Gateway subscription.PaddleGateway
}

func newHandler(d deps) http.Handler {
	cfg := d.Config
	tokens := auth.NewTokenIssuer([]byte(cfg.JWTSecret), d.Now)
	authHandler := auth.NewHandler(auth.NewService(d.DB, d.Mailer, tokens, cfg.FrontendURL, d.Now))
	catalog := subscription.NewCatalog(cfg.PaddlePriceIDMonthly, cfg.PaddlePriceIDYearly)
	subService := subscription.NewService(d.DB, catalog, d.Gateway, d.Now)
	subHandler := subscription.NewHandler(subService)
	webhookHandler := subscription.NewWebhookHandler(subService, paddle.NewWebhookVerifier(cfg.PaddleWebhookSecret))
	requireAuth := httpx.RequireAuth(tokens.Verify)
	protected := func(h http.HandlerFunc) http.Handler { return requireAuth(h) }

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)

	mux.HandleFunc("POST /api/v1/auth/magic-link", authHandler.RequestMagicLink)
	mux.HandleFunc("POST /api/v1/auth/magic-link/verify", authHandler.VerifyMagicLink)
	mux.HandleFunc("POST /api/v1/auth/refresh", authHandler.Refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", authHandler.Logout)

	mux.HandleFunc("GET /api/v1/plans", subHandler.ListPlans)
	mux.Handle("POST /api/v1/webhooks/paddle", webhookHandler)

	mux.Handle("GET /api/v1/subscription", protected(subHandler.GetSubscription))
	mux.Handle("POST /api/v1/subscription/cancellation", protected(subHandler.ScheduleCancellation))
	mux.Handle("DELETE /api/v1/subscription/cancellation", protected(subHandler.RemoveCancellation))
	mux.Handle("PATCH /api/v1/subscription", protected(subHandler.ChangeInterval))
	mux.Handle("GET /api/v1/entitlements", protected(subHandler.ListEntitlements))

	return httpx.CORS(cfg.CORSOrigin)(mux)
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
