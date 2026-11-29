package paddle

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	sdk "github.com/PaddleHQ/paddle-go-sdk/v6"
)

const callTimeout = 10 * time.Second

// Gateway calls the Paddle subscription API through the official SDK.
type Gateway struct {
	client *sdk.SDK
}

// NewGateway returns a Gateway. An empty baseURL selects the Paddle production API.
func NewGateway(apiKey, baseURL string) (*Gateway, error) {
	var opts []sdk.Option
	if baseURL != "" {
		u, err := url.Parse(baseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, errors.New("paddle: base URL must be an http or https URL with a host")
		}
		opts = append(opts, sdk.WithBaseURL(baseURL))
	}
	client, err := sdk.New(apiKey, opts...)
	if err != nil {
		return nil, fmt.Errorf("paddle: create client: %w", err)
	}
	return &Gateway{client: client}, nil
}

// CancelAtPeriodEnd schedules the cancellation at the end of the current billing period.
func (g *Gateway) CancelAtPeriodEnd(ctx context.Context, subscriptionID string) (Subscription, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// Why: EffectiveFrom is sent explicitly so a change of the Paddle default cannot cancel immediately.
	res, err := g.client.CancelSubscription(ctx, &sdk.CancelSubscriptionRequest{
		SubscriptionID: subscriptionID,
		EffectiveFrom:  sdk.PtrTo(sdk.EffectiveFromNextBillingPeriod),
	})
	return fromResponse(res, err)
}

// RemoveScheduledChange clears the scheduled change of the subscription.
func (g *Gateway) RemoveScheduledChange(ctx context.Context, subscriptionID string) (Subscription, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := g.client.UpdateSubscription(ctx, &sdk.UpdateSubscriptionRequest{
		SubscriptionID:  subscriptionID,
		ScheduledChange: sdk.NewNullPatchField[*sdk.SubscriptionScheduledChange](),
	})
	return fromResponse(res, err)
}

// ChangePrice replaces the subscription item with priceID, prorated on the next billing period.
func (g *Gateway) ChangePrice(ctx context.Context, subscriptionID, priceID string) (Subscription, error) {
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

func fromResponse(res *sdk.Subscription, err error) (Subscription, error) {
	if err != nil {
		return Subscription{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	if res == nil {
		return Subscription{}, fmt.Errorf("%w: empty subscription in response", ErrProvider)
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
	userID, _ := res.CustomData["user_id"].(string)

	sub, convErr := raw.toSubscription(userID)
	if convErr != nil {
		return Subscription{}, fmt.Errorf("%w: unexpected subscription in response: %v", ErrProvider, convErr)
	}
	return sub, nil
}
