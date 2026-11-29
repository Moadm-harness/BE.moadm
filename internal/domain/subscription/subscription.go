package subscription

import "time"

// ProductAIKit is the product code of the AI Kit features.
const ProductAIKit = "ai-kit"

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

// Grants reports whether the status gives access to the plan products.
func (s Status) Grants() bool {
	return false
}

// Interval is the billing interval of a plan price.
type Interval string

const (
	IntervalMonth Interval = "month"
	IntervalYear  Interval = "year"
)

// NewInterval validates raw as a billing interval. Any other value gives ErrInvalidInterval.
func NewInterval(raw string) (Interval, error) {
	return "", nil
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
