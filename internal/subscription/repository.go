package subscription

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

type subscriptionRecord struct {
	userID      string
	paddleID    string
	customerID  string
	status      Status
	price       planPrice
	periodStart *time.Time
	periodEnd   *time.Time
	change      *paddle.ScheduledChange
	version     time.Time
	createdAt   time.Time
	updatedAt   time.Time
}

const subscriptionColumns = `id, user_id, paddle_subscription_id, paddle_customer_id, status,
	plan_code, price_id, billing_interval, current_period_start, current_period_end,
	scheduled_change_action, scheduled_change_at, created_at, updated_at`

var grantingPlaceholders = strings.TrimSuffix(strings.Repeat("?, ", len(grantingStatuses())), ", ")

func findValid(ctx context.Context, q db.DBTX, userID string) (*Subscription, error) {
	args := append([]any{userID}, grantingStatuses()...)
	return scanSubscription(q.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions
		 WHERE user_id = ? AND status IN (`+grantingPlaceholders+`)
		 ORDER BY created_at DESC, id DESC LIMIT 1`, args...))
}

func findOwn(ctx context.Context, q db.DBTX, userID string) (*Subscription, error) {
	args := append([]any{userID}, grantingStatuses()...)
	return scanSubscription(q.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions
		 WHERE user_id = ?
		 ORDER BY (status IN (`+grantingPlaceholders+`)) DESC, created_at DESC, id DESC LIMIT 1`, args...))
}

func findByPaddleID(ctx context.Context, q db.DBTX, paddleID string) (*Subscription, error) {
	return scanSubscription(q.QueryRowContext(ctx,
		`SELECT `+subscriptionColumns+` FROM subscriptions WHERE paddle_subscription_id = ?`, paddleID))
}

func scanSubscription(row *sql.Row) (*Subscription, error) {
	var (
		s                      Subscription
		status                 string
		periodStart, periodEnd sql.NullInt64
		changeAction           sql.NullString
		changeAt               sql.NullInt64
		createdAt, updatedAt   int64
	)
	err := row.Scan(&s.ID, &s.UserID, &s.PaddleSubscriptionID, &s.PaddleCustomerID, &status,
		&s.PlanCode, &s.PriceID, &s.Interval, &periodStart, &periodEnd,
		&changeAction, &changeAt, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.Status = Status(status)
	s.CurrentPeriodStart = timeOrNil(periodStart)
	s.CurrentPeriodEnd = timeOrNil(periodEnd)
	if changeAction.Valid {
		s.ScheduledChange = &ScheduledChange{Action: changeAction.String, EffectiveAt: time.UnixMicro(changeAt.Int64).UTC()}
	}
	s.CreatedAt = time.UnixMicro(createdAt).UTC()
	s.UpdatedAt = time.UnixMicro(updatedAt).UTC()
	return &s, nil
}

func findOwnerAndVersion(ctx context.Context, q db.DBTX, paddleID string) (userID string, version int64, found bool, err error) {
	err = q.QueryRowContext(ctx,
		`SELECT user_id, paddle_occurred_at FROM subscriptions WHERE paddle_subscription_id = ?`,
		paddleID).Scan(&userID, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	return userID, version, true, nil
}

func userExists(ctx context.Context, q db.DBTX, userID string) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)`, userID).Scan(&exists)
	return exists, err
}

// Why: an empty price_id means the Paddle price is not configured, so the stored plan and interval stay.
const upsertSubscriptionSQL = `
INSERT INTO subscriptions (
	user_id, paddle_subscription_id, paddle_customer_id, status,
	plan_code, price_id, billing_interval,
	current_period_start, current_period_end,
	scheduled_change_action, scheduled_change_at,
	paddle_occurred_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (paddle_subscription_id) DO UPDATE SET
	status = excluded.status,
	paddle_customer_id = excluded.paddle_customer_id,
	current_period_start = excluded.current_period_start,
	current_period_end = excluded.current_period_end,
	scheduled_change_action = excluded.scheduled_change_action,
	scheduled_change_at = excluded.scheduled_change_at,
	paddle_occurred_at = excluded.paddle_occurred_at,
	updated_at = excluded.updated_at,
	plan_code = CASE WHEN excluded.price_id = '' THEN subscriptions.plan_code ELSE excluded.plan_code END,
	price_id = CASE WHEN excluded.price_id = '' THEN subscriptions.price_id ELSE excluded.price_id END,
	billing_interval = CASE WHEN excluded.price_id = '' THEN subscriptions.billing_interval ELSE excluded.billing_interval END`

func upsertSubscription(ctx context.Context, q db.DBTX, r subscriptionRecord) error {
	var changeAction, changeAt any
	if r.change != nil {
		changeAction, changeAt = r.change.Action, r.change.EffectiveAt.UnixMicro()
	}
	_, err := q.ExecContext(ctx, upsertSubscriptionSQL,
		r.userID, r.paddleID, r.customerID, string(r.status),
		r.price.planCode, r.price.priceID, r.price.interval,
		microOrNil(r.periodStart), microOrNil(r.periodEnd),
		changeAction, changeAt,
		r.version.UnixMicro(), r.createdAt.UnixMicro(), r.updatedAt.UnixMicro())
	return err
}

func insertWebhookEvent(ctx context.Context, q db.DBTX, ev paddle.Event, receivedAt time.Time) (bool, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO webhook_events (event_id, event_type, occurred_at, received_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (event_id) DO NOTHING`,
		ev.ID, ev.Type, ev.OccurredAt.UnixMicro(), receivedAt.UnixMicro())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func setWebhookResult(ctx context.Context, q db.DBTX, eventID string, result Result) error {
	_, err := q.ExecContext(ctx, `UPDATE webhook_events SET result = ? WHERE event_id = ?`, string(result), eventID)
	return err
}

func timeOrNil(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMicro(v.Int64).UTC()
	return &t
}

func microOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMicro()
}
