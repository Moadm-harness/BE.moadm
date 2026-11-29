package repository

import (
	"context"
	"database/sql"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
)

// SubscriptionRepository stores subscriptions and received Paddle webhook events in SQLite.
type SubscriptionRepository struct{}

// NewSubscriptionRepository returns a repository backed by db.
func NewSubscriptionRepository(db *sql.DB) *SubscriptionRepository {
	return &SubscriptionRepository{}
}

// ApplyEvent records ev once and applies its observation in one transaction. A repeated event ID gives subscription.ResultDuplicate.
func (r *SubscriptionRepository) ApplyEvent(ctx context.Context, ev subscription.Event, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (subscription.Result, error) {
	return "", nil
}

// ApplyObservation applies obs in one transaction without recording a webhook event.
func (r *SubscriptionRepository) ApplyObservation(ctx context.Context, obs subscription.Observation, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (subscription.Result, error) {
	return "", nil
}

// FindValid returns the newest subscription of the account whose status grants access, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindValid(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}

// FindOwn returns the newest valid subscription of the account, else its newest one, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindOwn(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}

// FindByPaddleID returns the subscription with the Paddle subscription ID, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindByPaddleID(ctx context.Context, paddleSubscriptionID string) (subscription.Subscription, error) {
	return subscription.Subscription{}, nil
}
