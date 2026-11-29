package rest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
)

const downloadWriteTimeout = 10 * time.Minute

// Why: the server's 10s read and 15s write limits are too short for a 50MB transfer, so only these handlers get longer ones.
func extendDeadlines(w http.ResponseWriter, r *http.Request, log *slog.Logger, read, write time.Duration) {
	rc := http.NewResponseController(w)
	now := time.Now()
	if read > 0 {
		logDeadlineError(r, log, rc.SetReadDeadline(now.Add(read)))
	}
	if write > 0 {
		logDeadlineError(r, log, rc.SetWriteDeadline(now.Add(write)))
	}
}

func logDeadlineError(r *http.Request, log *slog.Logger, err error) {
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.WarnContext(r.Context(), "extend connection deadline", "path", r.URL.Path, "error", err)
	}
}

func isTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

// Why: a client that hung up needs no answer and no error log; a failed GitHub or Paddle call is logged because RespondError skips known errors.
func respondError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	switch {
	case r.Context().Err() != nil && errors.Is(err, context.Canceled):
		err = httpx.ErrInvalidRequest
	case errors.Is(err, preset.ErrUpstreamFailed), errors.Is(err, purchase.ErrPaymentFailed):
		log.WarnContext(r.Context(), "upstream request failed", "path", r.URL.Path, "error", err)
	}
	httpx.RespondError(w, r, log, err)
}
