package rest

import (
	"context"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// Why: Paddle retries a webhook that gets no 200 within 5 seconds, so a slower run is rolled back and left to the retry.
const webhookTimeout = 4 * time.Second

// SubscriptionWebhookHook applies subscription.* events. Any other event type, or a body that is not JSON, is left ignored.
func SubscriptionWebhookHook(subs *usecase.SubscriptionUsecase) IgnoredEventHook {
	return func(ctx context.Context, body []byte) error {
		if !paddle.IsSubscriptionEvent(body) {
			return nil
		}
		ev, err := paddle.DecodeEvent(body)
		if err != nil {
			return fmt.Errorf("%w: %w", usecase.ErrInvalidPayload, err)
		}
		ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
		defer cancel()
		if _, err := subs.ProcessWebhook(ctx, ev); err != nil {
			return err
		}
		return nil
	}
}
