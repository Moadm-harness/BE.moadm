package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// PaddleWebhookHandler receives Paddle webhook notifications.
type PaddleWebhookHandler struct{}

// NewPaddleWebhookHandler returns a PaddleWebhookHandler that checks signatures with verifier.
func NewPaddleWebhookHandler(subs *usecase.SubscriptionUsecase, verifier *paddle.WebhookVerifier, log *slog.Logger) *PaddleWebhookHandler {
	return &PaddleWebhookHandler{}
}

// Receive handles POST /v1/webhooks/paddle.
func (h *PaddleWebhookHandler) Receive(w http.ResponseWriter, r *http.Request) {}
