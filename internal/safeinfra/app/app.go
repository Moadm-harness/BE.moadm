package app

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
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
	if db == nil || deps.Clock == nil {
		return nil, errors.New("app: db and clock are required")
	}
	mux := http.NewServeMux()
	return httpx.CORS(httpx.Origin(cfg.FEBaseURL), httpx.LimitBody(mux, httpx.MaxBodyBytes)), nil
}
