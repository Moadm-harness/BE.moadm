package subscription

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const (
	maxWebhookBodyBytes = 1 << 20
	webhookTimeout      = 4 * time.Second
)

// NewWebhookHandler serves POST /api/v1/webhooks/paddle.
func NewWebhookHandler(svc *Service, verifier *paddle.WebhookVerifier) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Why: the size check runs before the signature check, so an oversized body is 400 even when unsigned.
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes))
		if err != nil {
			httpx.WriteError(w, paddle.ErrInvalidPayload, errorMappings)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := verifier.Verify(r); err != nil {
			httpx.WriteError(w, err, errorMappings)
			return
		}
		ev, err := paddle.DecodeEvent(body)
		if err != nil {
			httpx.WriteError(w, err, errorMappings)
			return
		}

		// Why: Paddle retries when it gets no 200 within 5 seconds, so a slow run is rolled back and retried.
		ctx, cancel := context.WithTimeout(r.Context(), webhookTimeout)
		defer cancel()
		if _, err := svc.ProcessWebhook(ctx, ev); err != nil {
			httpx.WriteError(w, fmt.Errorf("process webhook event %s: %w", ev.ID, err), nil)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}
