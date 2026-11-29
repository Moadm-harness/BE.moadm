package app

import (
	"context"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// Why: without Paddle settings free presets still sell; paid purchases and webhooks get 503 and no empty-secret check runs.
type disabledPayment struct{}

func (disabledPayment) CreateTransaction(context.Context, purchase.PaymentRequest) (string, error) {
	return "", purchase.ErrPaymentDisabled
}

func (disabledPayment) ParseWebhook(string, []byte) (purchase.PaymentEvent, error) {
	return purchase.PaymentEvent{}, purchase.ErrPaymentDisabled
}

// Why: an injected Options.Payment is a test double, so it is used and payments stay on whatever the settings say.
func paymentFor(cfg Config, opts Options) (usecase.PaymentProvider, bool) {
	if opts.Payment != nil {
		return opts.Payment, true
	}
	if !cfg.MarketplacePaymentEnabled() {
		return disabledPayment{}, false
	}
	verifier, err := paddle.NewWebhookVerifier(cfg.PaddleWebhookSecret, opts.Clock)
	if err != nil {
		panic(fmt.Sprintf("app: %v", err))
	}
	client := paddle.NewClient(paddle.Config{APIKey: cfg.PaddleAPIKey, BaseURL: cfg.PaddleAPIBaseURL()})
	return &paddle.Payment{Client: client, WebhookVerifier: verifier}, true
}
