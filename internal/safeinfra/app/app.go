package app

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/auth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/credential"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mcpserver"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/oauth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

// Why: a fixed HKDF label derives the cursor key from the master key without another environment variable.
const cursorKeyInfo = "safeinfra/mcp-cursor/v1"

// Clock returns the current time.
type Clock interface {
	Now() time.Time
}

// Deps are the external dependencies. Tests replace them with fakes. GCP may be nil: then GCP keys are unsupported.
type Deps struct {
	Clock        Clock
	Mailer       mail.Sender
	Providers    map[string]cloud.Provider
	GCP          cloud.GCPProvider
	Subscription subscription.Checker
}

// New wires the services and returns the HTTP handler.
func New(cfg config.Config, db *sql.DB, deps Deps) (http.Handler, error) {
	if db == nil || deps.Clock == nil || deps.Mailer == nil || len(deps.Providers) == 0 || deps.Subscription == nil {
		return nil, errors.New("app: db, clock, mailer, providers and subscription are required")
	}
	log := slog.Default()
	now := deps.Clock.Now

	browserTokens := auth.NewJWT(cfg.JWTSecret, cfg.PublicBaseURL, now)
	authSvc := auth.NewService(store.NewAuth(db), deps.Mailer, browserTokens, cfg.FEBaseURL, now, log)
	requireUser := httpx.RequireUser(browserTokens.Verify)

	secretCipher, err := credential.NewCipher(cfg.MasterKey)
	if err != nil {
		return nil, err
	}
	validators := make(map[string]credential.Validator, len(deps.Providers)+1)
	for name, p := range deps.Providers {
		validators[name] = p
	}
	if deps.GCP != nil {
		validators[cloud.ProviderGCP] = deps.GCP
	}
	credSvc := credential.NewService(store.NewCredentials(db), secretCipher, validators, now, log)
	oauthSvc := oauth.NewService(store.NewOAuth(db), cfg.PublicBaseURL, cfg.FEBaseURL, now, log)

	cursorKey, err := hkdf.Key(sha256.New, cfg.MasterKey, nil, cursorKeyInfo, 32)
	if err != nil {
		return nil, err
	}
	mcpHandler, err := mcpserver.NewHandler(mcpserver.Config{
		ResourceMetadataURL: cfg.PublicBaseURL + oauth.ResourceMetadataPath,
		Verify: func(ctx context.Context, raw string) (string, time.Time, error) {
			userID, expiresAt, err := oauthSvc.VerifyAccessToken(ctx, raw)
			if errors.Is(err, oauth.ErrInvalidToken) {
				return "", time.Time{}, mcpserver.ErrInvalidToken
			}
			return userID, expiresAt, err
		},
		Subscription: deps.Subscription,
		Lookup:       credSvc,
		Decrypter:    credSvc,
		Providers:    deps.Providers,
		GCP:          deps.GCP,
		Audit:        store.NewAudit(db),
		CursorKey:    cursorKey,
		Now:          now,
		Logger:       log,
	})
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	auth.NewHandler(authSvc).Register(mux)
	credential.NewHandler(credSvc).Register(mux, requireUser)
	oauth.NewHandler(oauthSvc).Register(mux, requireUser)
	mux.Handle("/mcp", mcpHandler)
	return httpx.CORS(httpx.Origin(cfg.FEBaseURL), httpx.LimitBody(mux, httpx.MaxBodyBytes)), nil
}

// NewSubscription returns the Paddle subscription checker, or AlwaysAllow with a warning when Paddle is not set.
func NewSubscription(cfg config.Config, db *sql.DB, now func() time.Time, log *slog.Logger) subscription.Checker {
	if !cfg.SubscriptionEnabled() {
		log.Warn("PADDLE_API_KEY is not set: the subscription check is off and every user may call every tool", "env", cfg.Env)
		return subscription.AlwaysAllow{}
	}
	return subscription.NewPaddle(store.NewSubscriptions(db), subscription.PaddleConfig{
		APIKey:          cfg.Paddle.APIKey,
		BaseURL:         cfg.Paddle.BaseURL,
		AllowedPriceIDs: cfg.Paddle.AllowedPriceIDs,
		Now:             now,
		Logger:          log,
	})
}
