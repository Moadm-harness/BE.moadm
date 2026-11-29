package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const subscriptionColumns = `id, account_id, paddle_subscription_id, paddle_customer_id, status, plan_code, price_id, billing_interval,
	current_period_start, current_period_end, scheduled_change_action, scheduled_change_at, paddle_occurred_at, created_at, updated_at`

const upsertSubscription = `INSERT INTO subscriptions (` + subscriptionColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (paddle_subscription_id) DO UPDATE SET
	    paddle_customer_id = excluded.paddle_customer_id,
	    status = excluded.status,
	    plan_code = excluded.plan_code,
	    price_id = excluded.price_id,
	    billing_interval = excluded.billing_interval,
	    current_period_start = excluded.current_period_start,
	    current_period_end = excluded.current_period_end,
	    scheduled_change_action = excluded.scheduled_change_action,
	    scheduled_change_at = excluded.scheduled_change_at,
	    paddle_occurred_at = excluded.paddle_occurred_at,
	    updated_at = excluded.updated_at`

// SubscriptionRepository stores subscriptions and received Paddle webhook events in SQLite.
type SubscriptionRepository struct {
	db *sql.DB
}

// NewSubscriptionRepository returns a repository backed by db.
func NewSubscriptionRepository(db *sql.DB) *SubscriptionRepository {
	return &SubscriptionRepository{db: db}
}

// ApplyEvent records ev once and applies its observation in one transaction. A repeated event ID gives subscription.ResultDuplicate.
func (r *SubscriptionRepository) ApplyEvent(ctx context.Context, ev subscription.Event, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (_ subscription.Result, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin webhook event: %w", err)
	}
	defer rollback(tx, &err)
	res, err := tx.ExecContext(ctx,
		`INSERT INTO subscription_webhook_events (event_id, event_type, occurred_at, received_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (event_id) DO NOTHING`,
		ev.ID, ev.Type, clock.Format(ev.OccurredAt), clock.Format(cand.Now))
	if err != nil {
		return "", fmt.Errorf("insert webhook event: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", fmt.Errorf("insert webhook event rows: %w", err)
	}
	result := subscription.ResultDuplicate
	if n > 0 {
		result = subscription.ResultIgnored
		if ev.Observation != nil {
			if result, err = applyObservation(ctx, tx, *ev.Observation, version, cand, decide); err != nil {
				return "", err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE subscription_webhook_events SET result = ? WHERE event_id = ?`, string(result), ev.ID); err != nil {
			return "", fmt.Errorf("record webhook event result: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("commit webhook event: %w", err)
	}
	return result, nil
}

// ApplyObservation applies obs in one transaction without recording a webhook event.
func (r *SubscriptionRepository) ApplyObservation(ctx context.Context, obs subscription.Observation, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (_ subscription.Result, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin subscription observation: %w", err)
	}
	defer rollback(tx, &err)
	result, err := applyObservation(ctx, tx, obs, version, cand, decide)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("commit subscription observation: %w", err)
	}
	return result, nil
}

// FindValid returns the newest subscription of the account whose status grants access, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindValid(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return scanSubscription(r.db.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions
		 WHERE account_id = ? AND status IN (`+grantingPlaceholders+`)
		 ORDER BY created_at DESC, rowid DESC LIMIT 1`,
		append([]any{accountID}, grantingArgs()...)...))
}

// FindOwn returns the newest valid subscription of the account, else its newest one, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindOwn(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return scanSubscription(r.db.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions
		 WHERE account_id = ?
		 ORDER BY status IN (`+grantingPlaceholders+`) DESC, created_at DESC, rowid DESC LIMIT 1`,
		append([]any{accountID}, grantingArgs()...)...))
}

// FindByPaddleID returns the subscription with the Paddle subscription ID, or subscription.ErrNotFound.
func (r *SubscriptionRepository) FindByPaddleID(ctx context.Context, paddleSubscriptionID string) (subscription.Subscription, error) {
	return scanSubscription(r.db.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions WHERE paddle_subscription_id = ?`, paddleSubscriptionID))
}

var grantingPlaceholders = strings.TrimSuffix(strings.Repeat("?, ", len(subscription.GrantingStatuses())), ", ")

func grantingArgs() []any {
	statuses := subscription.GrantingStatuses()
	args := make([]any, 0, len(statuses))
	for _, s := range statuses {
		args = append(args, string(s))
	}
	return args
}

func applyObservation(ctx context.Context, tx *sql.Tx, obs subscription.Observation, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (subscription.Result, error) {
	var existing *subscription.Subscription
	stored, err := scanSubscription(tx.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions WHERE paddle_subscription_id = ?`, obs.PaddleSubscriptionID))
	switch {
	case err == nil:
		existing = &stored
	case !errors.Is(err, subscription.ErrNotFound):
		return "", err
	}
	accountExists := false
	if obs.AccountID != "" {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE id = ?`, obs.AccountID).Scan(&n); err != nil {
			return "", fmt.Errorf("count subscription owner: %w", err)
		}
		accountExists = n > 0
	}
	result, row := decide(existing, obs, version, accountExists, cand)
	if result != subscription.ResultProcessed {
		return result, nil
	}
	if row == nil {
		return "", errors.New("decide gave processed without a row")
	}
	var action, actionAt any
	if c := row.ScheduledChange; c != nil {
		action, actionAt = c.Action, clock.Format(c.EffectiveAt)
	}
	if _, err := tx.ExecContext(ctx, upsertSubscription,
		row.ID, row.AccountID, row.PaddleSubscriptionID, row.PaddleCustomerID, string(row.Status), row.PlanCode, row.PriceID, string(row.Interval),
		formatNullTime(row.CurrentPeriodStart), formatNullTime(row.CurrentPeriodEnd), action, actionAt,
		row.Version, clock.Format(row.CreatedAt), clock.Format(row.UpdatedAt)); err != nil {
		return "", fmt.Errorf("upsert subscription: %w", err)
	}
	return result, nil
}

func scanSubscription(row rowScanner) (subscription.Subscription, error) {
	var (
		s                    subscription.Subscription
		status, interval     string
		start, end, actionAt sql.NullString
		action               sql.NullString
		created, updated     string
	)
	err := row.Scan(&s.ID, &s.AccountID, &s.PaddleSubscriptionID, &s.PaddleCustomerID, &status, &s.PlanCode, &s.PriceID, &interval,
		&start, &end, &action, &actionAt, &s.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return subscription.Subscription{}, subscription.ErrNotFound
	}
	if err != nil {
		return subscription.Subscription{}, fmt.Errorf("select subscription: %w", err)
	}
	s.Status, s.Interval = subscription.Status(status), subscription.Interval(interval)
	if s.CurrentPeriodStart, err = parseNullTime("subscriptions.current_period_start", start); err != nil {
		return subscription.Subscription{}, err
	}
	if s.CurrentPeriodEnd, err = parseNullTime("subscriptions.current_period_end", end); err != nil {
		return subscription.Subscription{}, err
	}
	effectiveAt, err := parseNullTime("subscriptions.scheduled_change_at", actionAt)
	if err != nil {
		return subscription.Subscription{}, err
	}
	if action.Valid && effectiveAt != nil {
		s.ScheduledChange = &subscription.ScheduledChange{Action: action.String, EffectiveAt: *effectiveAt}
	}
	if s.CreatedAt, err = parseTime("subscriptions.created_at", created); err != nil {
		return subscription.Subscription{}, err
	}
	if s.UpdatedAt, err = parseTime("subscriptions.updated_at", updated); err != nil {
		return subscription.Subscription{}, err
	}
	return s, nil
}

func parseNullTime(column string, value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	t, err := parseTime(column, value.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func formatNullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return clock.Format(*t)
}
