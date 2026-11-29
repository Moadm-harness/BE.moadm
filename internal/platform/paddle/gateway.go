package paddle

import (
	"context"
	"fmt"
	"net/http"
	"time"

	sdk "github.com/PaddleHQ/paddle-go-sdk/v6"
)

const callTimeout = 8 * time.Second

// Gateway calls the Paddle subscription API through the official SDK.
type Gateway struct {
	client *sdk.SDK
}

// NewGateway returns a Gateway. An empty baseURL selects the Paddle production API.
func NewGateway(apiKey, baseURL string) (*Gateway, error) {
	// Why: a followed 301/302 turns PATCH or POST into GET, so an unchanged subscription could be read back as a success.
	httpClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	opts := []sdk.Option{sdk.WithClient(httpClient)}
	if baseURL != "" {
		opts = append(opts, sdk.WithBaseURL(baseURL))
	}
	client, err := sdk.New(apiKey, opts...)
	if err != nil {
		return nil, fmt.Errorf("create paddle client: %w", err)
	}
	return &Gateway{client: client}, nil
}

// GetSubscription reads the current state of the subscription from Paddle.
func (g *Gateway) GetSubscription(ctx context.Context, subscriptionID string) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := g.client.GetSubscription(ctx, &sdk.GetSubscriptionRequest{SubscriptionID: subscriptionID})
	return fromResponse(res, err)
}

// CancelAtPeriodEnd schedules the cancellation at the end of the current billing period.
func (g *Gateway) CancelAtPeriodEnd(ctx context.Context, subscriptionID string) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// Why: EffectiveFrom is sent explicitly so a change of the Paddle default cannot cancel at once.
	res, err := g.client.CancelSubscription(ctx, &sdk.CancelSubscriptionRequest{
		SubscriptionID: subscriptionID,
		EffectiveFrom:  sdk.PtrTo(sdk.EffectiveFromNextBillingPeriod),
	})
	return fromResponse(res, err)
}

// RemoveScheduledChange clears the scheduled change of the subscription.
func (g *Gateway) RemoveScheduledChange(ctx context.Context, subscriptionID string) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := g.client.UpdateSubscription(ctx, &sdk.UpdateSubscriptionRequest{
		SubscriptionID:  subscriptionID,
		ScheduledChange: sdk.NewNullPatchField[*sdk.SubscriptionScheduledChange](),
	})
	return fromResponse(res, err)
}

// ChangePrice replaces the subscription item with priceID, prorated on the next billing period.
func (g *Gateway) ChangePrice(ctx context.Context, subscriptionID, priceID string) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	item := sdk.NewUpdateSubscriptionItemsSubscriptionUpdateItemFromCatalog(&sdk.SubscriptionUpdateItemFromCatalog{
		PriceID:  priceID,
		Quantity: 1,
	})
	res, err := g.client.UpdateSubscription(ctx, &sdk.UpdateSubscriptionRequest{
		SubscriptionID:       subscriptionID,
		Items:                sdk.NewPatchField([]sdk.UpdateSubscriptionItems{*item}),
		ProrationBillingMode: sdk.NewPatchField(sdk.ProrationBillingModeProratedNextBillingPeriod),
	})
	return fromResponse(res, err)
}

func fromResponse(res *sdk.Subscription, err error) (Snapshot, error) {
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	if res == nil {
		return Snapshot{}, fmt.Errorf("%w: empty subscription in response", ErrProvider)
	}
	raw := subscriptionJSON{
		ID:         res.ID,
		Status:     string(res.Status),
		CustomerID: res.CustomerID,
		CreatedAt:  res.CreatedAt,
		UpdatedAt:  res.UpdatedAt,
	}
	if p := res.CurrentBillingPeriod; p != nil {
		raw.CurrentBillingPeriod = &periodJSON{StartsAt: p.StartsAt, EndsAt: p.EndsAt}
	}
	if c := res.ScheduledChange; c != nil {
		raw.ScheduledChange = &changeJSON{Action: string(c.Action), EffectiveAt: c.EffectiveAt}
	}
	for _, item := range res.Items {
		var it itemJSON
		it.Price.ID = item.Price.ID
		raw.Items = append(raw.Items, it)
	}
	accountID, _ := res.CustomData[accountIDKey].(string)
	snap, err := raw.snapshot(accountID)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: unexpected subscription in response: %w", ErrProvider, err)
	}
	return snap, nil
}
