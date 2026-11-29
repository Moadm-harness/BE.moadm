package app

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/auth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

// Clock returns the current time.
type Clock interface {
	Now() time.Time
}

// Deps are the external dependencies. Tests replace them with fakes.
type Deps struct {
	Clock        Clock
	Mailer       mail.Sender
	Providers    map[string]cloud.Provider
	Subscription subscription.Checker
}

// New wires the services and returns the HTTP handler.
func New(cfg config.Config, db *sql.DB, deps Deps) (http.Handler, error) {
	if db == nil || deps.Clock == nil || deps.Mailer == nil {
		return nil, errors.New("app: db, clock and mailer are required")
	}
	log := slog.Default()
	now := deps.Clock.Now

	browserTokens := auth.NewJWT(cfg.JWTSecret, cfg.PublicBaseURL, now)
	authSvc := auth.NewService(store.NewAuth(db), deps.Mailer, browserTokens, cfg.FEBaseURL, now, log)

	mux := http.NewServeMux()
	auth.NewHandler(authSvc).Register(mux)
	return httpx.CORS(httpx.Origin(cfg.FEBaseURL), httpx.LimitBody(mux, httpx.MaxBodyBytes)), nil
}
