package subscription

import (
	"slices"
	"time"
)

// ProductAIKit is the product code of the AI Kit features.
const ProductAIKit = "ai-kit"

// ProductSaaSInfo is the product code of the SaaS Info MCP (/mcp).
const ProductSaaSInfo = "saas-info"

// ActionCancel is the scheduled change action that ends the subscription at the period end.
const ActionCancel = "cancel"

// Status is the Paddle subscription status stored for a subscription.
type Status string

const (
	StatusActive   Status = "active"
	StatusTrialing Status = "trialing"
	StatusPastDue  Status = "past_due"
	StatusPaused   Status = "paused"
	StatusCanceled Status = "canceled"
)

var statuses = []Status{StatusActive, StatusTrialing, StatusPastDue, StatusPaused, StatusCanceled}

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
	return slices.Contains(statuses, s)
}

// GrantingStatuses returns every status for which Grants is true.
func GrantingStatuses() []Status {
	var out []Status
	for _, s := range statuses {
		if s.Grants() {
			out = append(out, s)
		}
	}
	return out
}

// Interval is the billing interval of a plan price.
type Interval string

const (
	IntervalMonth Interval = "month"
	IntervalYear  Interval = "year"
)

// NewInterval validates raw as a billing interval. Any other value gives ErrInvalidInterval.
func NewInterval(raw string) (Interval, error) {
	switch i := Interval(raw); i {
	case IntervalMonth, IntervalYear:
		return i, nil
	default:
		return "", ErrInvalidInterval
	}
}

// ScheduledChange is a change Paddle applies to the subscription at EffectiveAt.
type ScheduledChange struct {
	Action      string
	EffectiveAt time.Time
}

// Subscription is one stored subscription of an account. Version is the Paddle time of the last applied state.
type Subscription struct {
	ID                   string
	AccountID            string
	PaddleSubscriptionID string
	PaddleCustomerID     string
	Status               Status
	PlanCode             string
	PriceID              string
	Interval             Interval
	CurrentPeriodStart   *time.Time
	CurrentPeriodEnd     *time.Time
	ScheduledChange      *ScheduledChange
	Version              int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
}
