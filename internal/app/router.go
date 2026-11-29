package app

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/rest"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
)

const (
	defaultBodyLimit = 64 << 10
	webhookBodyLimit = 1 << 20
)

// Why: mux.Handle and the body limit table use the same constants, so a typo cannot drop a route's limit.
const (
	patternCreatePreset  = "POST /v1/presets"
	patternSubmitVersion = "POST /v1/presets/{presetId}/versions"
	patternPaddleWebhook = "POST /v1/webhooks/paddle"
)

type routes struct {
	auth         *rest.AuthHandler
	survey       *rest.SurveyHandler
	kits         *rest.KitHandler
	connection   *rest.ConnectionHandler
	remote       *rest.RemoteHandler
	presets      *rest.PresetHandler
	reviews      *rest.PresetReviewHandler
	purchases    *rest.PurchaseHandler
	webhooks     *rest.WebhookHandler
	vaultMCP     http.Handler
	requireJWT   func(http.Handler) http.Handler
	requireKey   func(http.Handler) http.Handler
	requireAdmin func(http.Handler) http.Handler
	submitLimit  int64
	mcp          http.Handler

	subscription *rest.SubscriptionHandler
	requireAIKit func(http.Handler) http.Handler
	// Why: /mcp checks its own product, so a plan can later grant one product without the other.
	requireSaaSInfo func(http.Handler) http.Handler
}

// Why: the limit lookup is returned apart from the handler so NewHandler can apply it outermost.
func newRouter(rt routes, log *slog.Logger) (http.Handler, func(*http.Request) int64) {
	jwt := func(h http.HandlerFunc) http.Handler { return rt.requireJWT(h) }
	secretJWT := func(h http.HandlerFunc) http.Handler { return middleware.NoStore(rt.requireJWT(h)) }
	paidJWT := func(h http.HandlerFunc) http.Handler { return rt.requireJWT(rt.requireAIKit(h)) }
	paidSecretJWT := func(h http.HandlerFunc) http.Handler { return middleware.NoStore(rt.requireJWT(rt.requireAIKit(h))) }
	paidKey := func(h http.HandlerFunc) http.Handler { return middleware.NoStore(rt.requireKey(rt.requireAIKit(h))) }
	admin := func(h http.HandlerFunc) http.Handler { return rt.requireJWT(rt.requireAdmin(h)) }

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("POST /v1/auth/signup", rt.auth.Signup)
	mux.Handle("POST /v1/auth/login", middleware.NoStore(http.HandlerFunc(rt.auth.Login)))
	mux.HandleFunc("POST /v1/auth/verify-email", rt.auth.VerifyEmail)
	mux.HandleFunc("POST /v1/auth/verify-email/resend", rt.auth.ResendVerification)
	mux.Handle("GET /v1/survey", jwt(rt.survey.Get))
	mux.Handle("POST /v1/kits/preview", jwt(rt.survey.Preview))
	mux.Handle("POST /v1/kits", paidJWT(rt.kits.Create))
	mux.Handle("GET /v1/kits", jwt(rt.kits.List))
	mux.Handle("GET /v1/kits/{kitId}", jwt(rt.kits.Get))
	mux.Handle("PUT /v1/kits/{kitId}", paidJWT(rt.kits.Update))
	mux.Handle("DELETE /v1/kits/{kitId}", jwt(rt.kits.Delete))
	mux.Handle("POST /v1/kits/{kitId}/connection", paidSecretJWT(rt.connection.Connect))
	mux.Handle("GET /v1/account/key", secretJWT(rt.connection.KeyStatus))
	mux.Handle("POST /v1/account/key", secretJWT(rt.connection.RotateKey))
	mux.Handle("DELETE /v1/account/key", jwt(rt.connection.RevokeKey))
	mux.Handle("GET /v1/remote/kits/{kitId}", paidKey(rt.remote.Get))
	mcp := mcpRoute(rt.mcp, rt.requireKey, rt.requireSaaSInfo, log)
	mux.Handle("POST /mcp", mcp)
	mux.Handle("GET /mcp", mcp)
	mux.Handle("POST /vault/mcp", middleware.NoStore(rt.requireKey(rt.vaultMCP)))

	mux.HandleFunc("GET /v1/presets", rt.presets.ListPublic)
	mux.HandleFunc("GET /v1/presets/{presetId}", rt.presets.GetPublic)
	mux.Handle(patternCreatePreset, jwt(rt.presets.Create))
	mux.Handle("PATCH /v1/presets/{presetId}", jwt(rt.presets.Update))
	mux.Handle("DELETE /v1/presets/{presetId}", jwt(rt.presets.Delete))
	mux.Handle(patternSubmitVersion, jwt(rt.presets.SubmitVersion))
	mux.Handle("GET /v1/presets/{presetId}/download", jwt(rt.presets.Download))
	mux.Handle("GET /v1/account/presets", jwt(rt.presets.ListMine))
	mux.Handle("GET /v1/admin/preset-versions", admin(rt.reviews.List))
	mux.Handle("GET /v1/admin/preset-versions/{versionId}/download", admin(rt.reviews.Download))
	mux.Handle("POST /v1/admin/preset-versions/{versionId}/approve", admin(rt.reviews.Approve))
	mux.Handle("POST /v1/admin/preset-versions/{versionId}/reject", admin(rt.reviews.Reject))
	mux.Handle("POST /v1/presets/{presetId}/purchases", jwt(rt.purchases.Create))
	mux.Handle("GET /v1/account/purchases", jwt(rt.purchases.ListMine))
	mux.Handle(patternPaddleWebhook, webhookRoute(rt.webhooks, log))
	sub := newSubscriptionRoutes(rt.subscription, log)
	mux.HandleFunc("GET /v1/plans", sub.plans)
	mux.Handle("GET /v1/subscription", jwt(sub.get))
	mux.Handle("PATCH /v1/subscription", jwt(sub.changeInterval))
	mux.Handle("POST /v1/subscription/cancellation", jwt(sub.scheduleCancellation))
	mux.Handle("DELETE /v1/subscription/cancellation", jwt(sub.removeCancellation))
	mux.Handle("GET /v1/entitlements", jwt(sub.entitlements))

	limits := map[string]int64{
		patternCreatePreset:  rt.submitLimit,
		patternSubmitVersion: rt.submitLimit,
		patternPaddleWebhook: webhookBodyLimit,
	}
	limitFor := func(r *http.Request) int64 {
		_, pattern := mux.Handler(r)
		if limit, ok := limits[pattern]; ok {
			return limit
		}
		return defaultBodyLimit
	}
	return jsonFallback(mux, log), limitFor
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Why: with payments off the body is never read, so no webhook signature is ever checked with an empty secret.
func webhookRoute(h *rest.WebhookHandler, log *slog.Logger) http.Handler {
	if h == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.RespondError(w, r, log, purchase.ErrPaymentDisabled)
		})
	}
	return http.HandlerFunc(h.Paddle)
}

// Why: a declared oversized body is rejected before auth so it never reaches the account key or subscription lookup.
func mcpRoute(h http.Handler, requireKey, requireSaaSInfo func(http.Handler) http.Handler, log *slog.Logger) http.Handler {
	if h == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.RespondError(w, r, log, httpx.ErrSaaSInfoDisabled)
		})
	}
	guarded := middleware.NoStore(requireKey(requireSaaSInfo(h)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > defaultBodyLimit {
			httpx.RespondError(w, r, log, httpx.ErrPayloadTooLarge)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

type subscriptionRoutes struct {
	plans                http.HandlerFunc
	get                  http.HandlerFunc
	changeInterval       http.HandlerFunc
	scheduleCancellation http.HandlerFunc
	removeCancellation   http.HandlerFunc
	entitlements         http.HandlerFunc
}

// Why: with the subscription feature off the routes stay registered and answer 503, and the JWT routes still answer 401 first.
func newSubscriptionRoutes(s *rest.SubscriptionHandler, log *slog.Logger) subscriptionRoutes {
	if s == nil {
		off := func(w http.ResponseWriter, r *http.Request) {
			httpx.RespondError(w, r, log, httpx.ErrSubscriptionDisabled)
		}
		return subscriptionRoutes{off, off, off, off, off, off}
	}
	return subscriptionRoutes{
		plans:                s.Plans,
		get:                  s.Get,
		changeInterval:       s.ChangeInterval,
		scheduleCancellation: s.ScheduleCancellation,
		removeCancellation:   s.RemoveCancellation,
		entitlements:         s.Entitlements,
	}
}

// Why: a "/" catch-all would turn every 405 into 404, so the mux's own 404/405 answer is rewritten as JSON instead.
func jsonFallback(mux *http.ServeMux, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := &headerRecorder{header: http.Header{}}
		h.ServeHTTP(rec, r)
		switch {
		case rec.status == http.StatusMethodNotAllowed:
			w.Header().Set("Allow", rec.header.Get("Allow"))
			httpx.RespondError(w, r, log, httpx.ErrMethodNotAllowed)
		case rec.status >= 300 && rec.status < 400:
			w.Header().Set("Location", rec.header.Get("Location"))
			w.WriteHeader(rec.status)
		default:
			httpx.RespondError(w, r, log, httpx.ErrRouteNotFound)
		}
	})
}

type headerRecorder struct {
	header http.Header
	status int
}

func (r *headerRecorder) Header() http.Header { return r.header }

func (r *headerRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *headerRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return len(b), nil
}
