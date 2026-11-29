package usecase

import (
	"context"
	"io"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// SubscriptionUsecase reads and changes subscriptions, applies Paddle webhooks, and answers entitlement checks.
type SubscriptionUsecase struct{}

// NewSubscriptionUsecase returns a SubscriptionUsecase.
func NewSubscriptionUsecase(subs SubscriptionRepository, gateway PaddleGateway, catalog subscription.Catalog, c clock.Clock, rand io.Reader) *SubscriptionUsecase {
	return &SubscriptionUsecase{}
}

// Plans returns the plans with their Paddle price IDs.
func (u *SubscriptionUsecase) Plans() []subscription.Plan {
	return nil
}

// Own returns the subscription to show the account, or nil when the account has none.
func (u *SubscriptionUsecase) Own(ctx context.Context, accountID string) (*subscription.Subscription, error) {
	return nil, nil
}

// ScheduleCancellation cancels the account's valid subscription at the end of the billing period.
func (u *SubscriptionUsecase) ScheduleCancellation(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}

// RemoveCancellation removes the scheduled cancellation of the account's valid subscription.
func (u *SubscriptionUsecase) RemoveCancellation(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}

// ChangeInterval moves the account's valid subscription to the price of interval.
func (u *SubscriptionUsecase) ChangeInterval(ctx context.Context, accountID string, interval subscription.Interval) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}

// EntitledProducts returns the product codes the account may use.
func (u *SubscriptionUsecase) EntitledProducts(ctx context.Context, accountID string) ([]string, error) {
	return nil, nil
}

// ProcessWebhook records a verified Paddle event once and applies its subscription state.
func (u *SubscriptionUsecase) ProcessWebhook(ctx context.Context, ev paddle.Event) (subscription.Result, error) {
	return "", nil
}
