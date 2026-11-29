package usecase

import (
	"context"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// WebhookResult is what a verified webhook did. The handler logs it with the event and transaction IDs only.
type WebhookResult struct {
	Event   purchase.PaymentEvent
	Outcome purchase.EventOutcome
}

// PaymentWebhookUsecase applies payment provider webhooks to purchases.
type PaymentWebhookUsecase struct {
	purchases PurchaseRepository
	payment   PaymentProvider
	clock     clock.Clock
}

// NewPaymentWebhookUsecase returns a PaymentWebhookUsecase.
func NewPaymentWebhookUsecase(purchases PurchaseRepository, payment PaymentProvider, c clock.Clock) *PaymentWebhookUsecase {
	return &PaymentWebhookUsecase{purchases: purchases, payment: payment, clock: c}
}

// Handle verifies the signature over rawBody and applies the event. A bad signature gives purchase.ErrInvalidSignature.
func (u *PaymentWebhookUsecase) Handle(ctx context.Context, signature string, rawBody []byte) (WebhookResult, error) {
	ev, err := u.payment.ParseWebhook(signature, rawBody)
	if err != nil {
		return WebhookResult{}, err
	}
	if !ev.Usable() {
		return WebhookResult{Event: ev, Outcome: purchase.OutcomeIgnored}, nil
	}
	outcome, err := u.purchases.ApplyPaymentEvent(ctx, ev, u.clock.Now())
	if err != nil {
		return WebhookResult{}, fmt.Errorf("apply payment event %s: %w", ev.ID, err)
	}
	return WebhookResult{Event: ev, Outcome: outcome}, nil
}
