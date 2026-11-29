package subscription

import "time"

// Result is the outcome of applying a Paddle observation. It is recorded in webhook_events.result.
type Result string

const (
	ResultProcessed Result = "processed"
	ResultStale     Result = "stale"
	ResultIgnored   Result = "ignored"
	ResultUnmatched Result = "unmatched"
	ResultDuplicate Result = "duplicate"
)

// Observation is the subscription state that Paddle reported. AccountID is the owner candidate from custom_data.
type Observation struct {
	PaddleSubscriptionID string
	PaddleCustomerID     string
	Status               string
	PriceIDs             []string
	CurrentPeriodStart   *time.Time
	CurrentPeriodEnd     *time.Time
	ScheduledChange      *ScheduledChange
	AccountID            string
	CreatedAt            time.Time
}

// Event is a Paddle webhook notification. Observation is nil for an event that is not a subscription.* event.
type Event struct {
	ID          string
	Type        string
	OccurredAt  time.Time
	Observation *Observation
}

// Candidate holds the values a new row gets: its ID and the current time.
type Candidate struct {
	ID  string
	Now time.Time
}

// DecideFunc is Decide with the catalog bound, so a repository can call it inside its transaction.
type DecideFunc func(existing *Subscription, obs Observation, version int64, accountExists bool, cand Candidate) (Result, *Subscription)

// Decide returns the result of applying obs at version and, for ResultProcessed, the row to store.
func Decide(existing *Subscription, obs Observation, version int64, accountExists bool, c Catalog, cand Candidate) (Result, *Subscription) {
	return "", nil
}
