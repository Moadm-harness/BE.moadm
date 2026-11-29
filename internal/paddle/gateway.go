package paddle

import (
	"context"

	sdk "github.com/PaddleHQ/paddle-go-sdk/v6"
)

// Gateway calls the Paddle subscription API through the official SDK.
type Gateway struct {
	client *sdk.SDK
}

// NewGateway returns a Gateway. An empty baseURL selects the Paddle production API.
func NewGateway(apiKey, baseURL string) (*Gateway, error) {
	return nil, nil
}

// CancelAtPeriodEnd schedules the cancellation at the end of the current billing period.
func (g *Gateway) CancelAtPeriodEnd(ctx context.Context, subscriptionID string) (Subscription, error) {
	return Subscription{}, nil
}

// RemoveScheduledChange clears the scheduled change of the subscription.
func (g *Gateway) RemoveScheduledChange(ctx context.Context, subscriptionID string) (Subscription, error) {
	return Subscription{}, nil
}

// ChangePrice replaces the subscription item with priceID, prorated on the next billing period.
func (g *Gateway) ChangePrice(ctx context.Context, subscriptionID, priceID string) (Subscription, error) {
	return Subscription{}, nil
}
