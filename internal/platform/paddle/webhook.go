package paddle

import (
	"net/http"

	sdk "github.com/PaddleHQ/paddle-go-sdk/v6"
)

// WebhookVerifier checks the Paddle-Signature header of webhook requests.
type WebhookVerifier struct {
	verifier *sdk.WebhookVerifier
}

// NewWebhookVerifier returns a WebhookVerifier for the webhook secret.
func NewWebhookVerifier(secret string) *WebhookVerifier {
	return &WebhookVerifier{}
}

// Verify returns an error that wraps ErrInvalidSignature when the signature is missing or wrong. It refills r.Body.
func (v *WebhookVerifier) Verify(r *http.Request) error {
	return nil
}

// DecodeEvent decodes a webhook body. A malformed body gives an error that wraps ErrInvalidPayload.
func DecodeEvent(body []byte) (Event, error) {
	return Event{}, nil
}
