package rest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// Why: Paddle retries a webhook that gets no 200 within 5 seconds, so a slower run is rolled back and left to the retry.
const webhookTimeout = 4 * time.Second

// PaddleWebhookHandler receives Paddle webhook notifications.
type PaddleWebhookHandler struct {
	subs     *usecase.SubscriptionUsecase
	verifier *paddle.WebhookVerifier
	log      *slog.Logger
}

// NewPaddleWebhookHandler returns a PaddleWebhookHandler that checks signatures with verifier.
func NewPaddleWebhookHandler(subs *usecase.SubscriptionUsecase, verifier *paddle.WebhookVerifier, log *slog.Logger) *PaddleWebhookHandler {
	return &PaddleWebhookHandler{subs: subs, verifier: verifier, log: log}
}

// Receive handles POST /v1/webhooks/paddle.
func (h *PaddleWebhookHandler) Receive(w http.ResponseWriter, r *http.Request) {
	// Why: the size check runs before the signature check, so an oversized body is 413 even when it is unsigned.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.RespondError(w, r, h.log, httpx.ErrPayloadTooLarge)
			return
		}
		httpx.RespondError(w, r, h.log, fmt.Errorf("%w: %w", usecase.ErrInvalidPayload, err))
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err := h.verifier.Verify(r); err != nil {
		h.log.WarnContext(r.Context(), "paddle webhook signature rejected", "error", err)
		httpx.RespondError(w, r, h.log, fmt.Errorf("%w: %w", usecase.ErrInvalidSignature, err))
		return
	}
	ev, err := paddle.DecodeEvent(body)
	if err != nil {
		httpx.RespondError(w, r, h.log, fmt.Errorf("%w: %w", usecase.ErrInvalidPayload, err))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), webhookTimeout)
	defer cancel()
	if _, err := h.subs.ProcessWebhook(ctx, ev); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
