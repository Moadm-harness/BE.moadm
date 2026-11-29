package main

import (
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/config"
	"github.com/Moadm-harness/BE.moadm/internal/db"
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
	return http.NewServeMux()
}
