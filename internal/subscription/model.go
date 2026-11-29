package subscription

import (
	"context"
	"slices"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

// Status is the Paddle subscription status stored in the subscriptions table.
type Status string

const (
	StatusActive   Status = "active"
	StatusTrialing Status = "trialing"
	StatusPastDue  Status = "past_due"
	StatusPaused   Status = "paused"
	StatusCanceled Status = "canceled"
)

var allStatuses = []Status{StatusActive, StatusTrialing, StatusPastDue, StatusPaused, StatusCanceled}

const actionCancel = "cancel"

// Grants reports whether the status gives access to the plan products.
func (s Status) Grants() bool {
	switch s {
	case StatusActive, StatusTrialing, StatusPastDue:
		return true
	default:
		return false
	}
}

func (s Status) known() bool {
	return slices.Contains(allStatuses, s)
}

func grantingStatuses() []any {
	var out []any
	for _, s := range allStatuses {
		if s.Grants() {
			out = append(out, string(s))
		}
	}
	return out
}

// Subscription is one row of the subscriptions table.
type Subscription struct {
	ID                   int64
	UserID               string
	PaddleSubscriptionID string
	PaddleCustomerID     string
	Status               Status
	PlanCode             string
	PriceID              string
	Interval             string
	CurrentPeriodStart   *time.Time
	CurrentPeriodEnd     *time.Time
	ScheduledChange      *ScheduledChange
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// ScheduledChange is the change Paddle applies at EffectiveAt.
type ScheduledChange struct {
	Action      string
	EffectiveAt time.Time
}

// PaddleGateway is the Paddle API surface the subscription use cases need.
type PaddleGateway interface {
	CancelAtPeriodEnd(ctx context.Context, subscriptionID string) (paddle.Subscription, error)
	RemoveScheduledChange(ctx context.Context, subscriptionID string) (paddle.Subscription, error)
	ChangePrice(ctx context.Context, subscriptionID, priceID string) (paddle.Subscription, error)
}
