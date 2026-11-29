package main

import (
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/config"
	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/mailer"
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
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	return httpx.CORS(d.Config.CORSOrigin)(mux)
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
