package subscription

import (
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

// NewWebhookHandler serves POST /api/v1/webhooks/paddle.
func NewWebhookHandler(svc *Service, verifier *paddle.WebhookVerifier) http.Handler {
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
}
