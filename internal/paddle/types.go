package paddle

import (
	"errors"
	"time"
)

var (
	ErrProvider         = errors.New("paddle: provider error")
	ErrInvalidSignature = errors.New("paddle: invalid webhook signature")
	ErrInvalidPayload   = errors.New("paddle: invalid webhook payload")
)

// Subscription is the provider-neutral view of a Paddle subscription.
type Subscription struct {
	ID                 string
	CustomerID         string
	Status             string
	PriceIDs           []string
	CurrentPeriodStart *time.Time
	CurrentPeriodEnd   *time.Time
	ScheduledChange    *ScheduledChange
	CustomUserID       string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ScheduledChange is a change Paddle applies to a subscription later.
type ScheduledChange struct {
	Action      string
	EffectiveAt time.Time
}

// Event is a decoded webhook notification. Subscription is set for subscription.* events only.
type Event struct {
	ID           string
	Type         string
	OccurredAt   time.Time
	Subscription *Subscription
}
