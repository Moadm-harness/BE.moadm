package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

// Subscriptions stores the Paddle subscription linked to each user.
type Subscriptions struct {
	db *sql.DB
}

var _ subscription.Links = (*Subscriptions)(nil)

// NewSubscriptions returns a Subscriptions backed by db.
func NewSubscriptions(db *sql.DB) *Subscriptions {
	return &Subscriptions{db: db}
}

// SubscriptionFor returns the subscription id linked to the user, or subscription.ErrNoLink.
func (s *Subscriptions) SubscriptionFor(ctx context.Context, userID string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT subscription_id FROM user_subscriptions WHERE user_id = ?`, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", subscription.ErrNoLink
	}
	return id, err
}

// Link links the user with email to subscriptionID, replacing an existing link. An unknown email returns
// subscription.ErrUserNotFound.
func (s *Subscriptions) Link(ctx context.Context, email, subscriptionID string, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO user_subscriptions (user_id, subscription_id, created_at, updated_at)
		SELECT id, ?, ?, ? FROM users WHERE email = ?
		ON CONFLICT (user_id) DO UPDATE SET subscription_id = excluded.subscription_id, updated_at = excluded.updated_at`,
		subscriptionID, now.Unix(), now.Unix(), email)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return subscription.ErrUserNotFound
	}
	return nil
}

// Unlink removes the link of the user with email. It returns subscription.ErrUserNotFound or
// subscription.ErrNoLink when there is nothing to remove.
func (s *Subscriptions) Unlink(ctx context.Context, email string) error {
	var userID string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return subscription.ErrUserNotFound
	}
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM user_subscriptions WHERE user_id = ?`, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return subscription.ErrNoLink
	}
	return nil
}

// List returns every link ordered by email.
func (s *Subscriptions) List(ctx context.Context) ([]subscription.Link, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.email, s.subscription_id, s.updated_at
		FROM user_subscriptions s JOIN users u ON u.id = s.user_id ORDER BY u.email`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []subscription.Link{}
	for rows.Next() {
		var l subscription.Link
		var updated int64
		if err := rows.Scan(&l.Email, &l.SubscriptionID, &updated); err != nil {
			return nil, err
		}
		l.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, l)
	}
	return out, rows.Err()
}
