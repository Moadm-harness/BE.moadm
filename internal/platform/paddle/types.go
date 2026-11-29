package paddle

import (
	"errors"
	"time"
)

var (
	ErrProvider         = errors.New("paddle provider error")
	ErrInvalidSignature = errors.New("paddle webhook signature is invalid")
	ErrInvalidPayload   = errors.New("paddle webhook payload is invalid")
)

// Snapshot is the provider-neutral view of a Paddle subscription. AccountID comes from custom_data.account_id.
type Snapshot struct {
	ID                 string
	CustomerID         string
	Status             string
	PriceIDs           []string
	CurrentPeriodStart *time.Time
	CurrentPeriodEnd   *time.Time
	ScheduledChange    *ScheduledChange
	AccountID          string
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
	Subscription *Snapshot
}
