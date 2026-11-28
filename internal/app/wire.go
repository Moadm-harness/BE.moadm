package app

import (
	"database/sql"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
)

// Options holds dependencies that tests can replace.
type Options struct {
	Survey          *survey.Survey
	Clock           clock.Clock
	BcryptCost      int
	HashLimiter     *hash.Limiter
	HashWaitTimeout time.Duration
	Rand            io.Reader
	Logger          *slog.Logger
	MigrationsFS    fs.FS
}

// NewHandler builds the full HTTP handler with middleware and routes.
func NewHandler(cfg Config, db *sql.DB, opts Options) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
	})
}
