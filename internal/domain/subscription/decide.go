package subscription

import "time"

// Result is the outcome of applying a Paddle observation. It is recorded in subscription_webhook_events.result.
type Result string

const (
	ResultProcessed Result = "processed"
	ResultStale     Result = "stale"
	ResultIgnored   Result = "ignored"
	ResultUnmatched Result = "unmatched"
	// Why: a repeated event ID keeps its first subscription_webhook_events row, so this value is returned but never stored.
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
	status := Status(obs.Status)
	if !status.known() {
		return ResultIgnored, nil
	}
	if existing == nil && (obs.AccountID == "" || !accountExists) {
		return ResultUnmatched, nil
	}
	if existing != nil && version < existing.Version {
		return ResultStale, nil
	}
	price, priceKnown := c.firstKnownPrice(obs.PriceIDs)
	if existing == nil && !priceKnown {
		return ResultIgnored, nil
	}

	row := Subscription{
		PaddleSubscriptionID: obs.PaddleSubscriptionID,
		PaddleCustomerID:     obs.PaddleCustomerID,
		Status:               status,
		PlanCode:             price.planCode,
		PriceID:              price.priceID,
		Interval:             price.interval,
		CurrentPeriodStart:   obs.CurrentPeriodStart,
		CurrentPeriodEnd:     obs.CurrentPeriodEnd,
		ScheduledChange:      obs.ScheduledChange,
		Version:              version,
		UpdatedAt:            cand.Now,
	}
	if existing == nil {
		row.ID, row.AccountID, row.CreatedAt = cand.ID, obs.AccountID, obs.CreatedAt
		if row.CreatedAt.IsZero() {
			row.CreatedAt = time.UnixMicro(version).UTC()
		}
		return ResultProcessed, &row
	}
	row.ID, row.AccountID, row.CreatedAt = existing.ID, existing.AccountID, existing.CreatedAt
	// Why: a price outside the catalog says nothing about the plan, so the stored plan, price, and interval stay.
	if !priceKnown {
		row.PlanCode, row.PriceID, row.Interval = existing.PlanCode, existing.PriceID, existing.Interval
	}
	return ResultProcessed, &row
}
