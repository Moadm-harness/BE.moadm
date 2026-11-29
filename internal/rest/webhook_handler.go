package rest

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// WebhookHandler receives payment provider webhooks.
type WebhookHandler struct {
	webhooks *usecase.PaymentWebhookUsecase
	log      *slog.Logger
}

// NewWebhookHandler returns a WebhookHandler.
func NewWebhookHandler(webhooks *usecase.PaymentWebhookUsecase, log *slog.Logger) *WebhookHandler {
	return &WebhookHandler{webhooks: webhooks, log: log}
}

// Paddle handles POST /v1/webhooks/paddle. The signature covers the raw body bytes, so the body is read as is.
func (h *WebhookHandler) Paddle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			err = httpx.ErrWebhookTooLarge
		} else {
			err = httpx.ErrInvalidRequest
		}
		httpx.RespondError(w, r, h.log, err)
		return
	}
	res, err := h.webhooks.Handle(r.Context(), r.Header.Get(paddle.SignatureHeader), body)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	h.logResult(r, res)
	httpx.JSON(w, http.StatusOK, struct{}{})
}

// Why: only the two IDs are logged; the body, the headers, and the secret never reach the log.
func (h *WebhookHandler) logResult(r *http.Request, res usecase.WebhookResult) {
	level := slog.LevelInfo
	if res.Outcome == purchase.OutcomeUnknownTransaction {
		level = slog.LevelWarn
	}
	h.log.Log(r.Context(), level, "payment webhook",
		"outcome", string(res.Outcome),
		"event_id", res.Event.ID,
		"transaction_id", res.Event.TransactionID)
}
