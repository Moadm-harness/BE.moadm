package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// ErrNoSubscription is returned when the account has no linked Paddle subscription.
var ErrNoSubscription = errors.New("auth: 연결된 구독 없음")

// SubscriptionStore finds the Paddle subscription linked to an account.
type SubscriptionStore interface {
	SubscriptionForAccount(ctx context.Context, accountID string) (string, error)
}

// SubscriptionLink is one account_subscriptions row with the account email.
type SubscriptionLink struct {
	AccountID      string
	Email          string
	SubscriptionID string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SQLiteSubscriptionStore keeps account ↔ subscription links in the account_subscriptions table.
type SQLiteSubscriptionStore struct {
	db *sql.DB
}

// NewSQLiteSubscriptionStore returns a store using db, which must already hold the app migrations.
func NewSQLiteSubscriptionStore(db *sql.DB) *SQLiteSubscriptionStore {
	return &SQLiteSubscriptionStore{db: db}
}

// SubscriptionForAccount returns the linked subscription id, or ErrNoSubscription.
func (s *SQLiteSubscriptionStore) SubscriptionForAccount(ctx context.Context, accountID string) (string, error) {
	var sub string
	err := s.db.QueryRowContext(ctx,
		`SELECT subscription_id FROM account_subscriptions WHERE account_id = ?`, accountID).Scan(&sub)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoSubscription
	}
	if err != nil {
		return "", fmt.Errorf("구독 연결 조회 실패: %w", err)
	}
	return sub, nil
}

// Link links accountID to subscriptionID, replacing an existing link. Malformed ids return paddle.ErrInvalidSubscriptionID.
func (s *SQLiteSubscriptionStore) Link(ctx context.Context, accountID, subscriptionID string, now time.Time) error {
	if !paddle.ValidSubscriptionID(subscriptionID) {
		return paddle.ErrInvalidSubscriptionID
	}
	at := clock.Format(now)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO account_subscriptions (account_id, subscription_id, created_at, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (account_id) DO UPDATE SET subscription_id = excluded.subscription_id, updated_at = excluded.updated_at`,
		accountID, subscriptionID, at, at)
	if err != nil {
		return fmt.Errorf("구독 연결 저장 실패: %w", err)
	}
	return nil
}

// Unlink removes the link of accountID, or returns ErrNoSubscription when there is none.
func (s *SQLiteSubscriptionStore) Unlink(ctx context.Context, accountID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM account_subscriptions WHERE account_id = ?`, accountID)
	if err != nil {
		return fmt.Errorf("구독 연결 삭제 실패: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("구독 연결 삭제 실패: %w", err)
	}
	if n == 0 {
		return ErrNoSubscription
	}
	return nil
}

// List returns every link ordered by account email.
func (s *SQLiteSubscriptionStore) List(ctx context.Context) ([]SubscriptionLink, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.account_id, a.email, s.subscription_id, s.created_at, s.updated_at
		 FROM account_subscriptions s JOIN accounts a ON a.id = s.account_id ORDER BY a.email`)
	if err != nil {
		return nil, fmt.Errorf("구독 연결 목록 조회 실패: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []SubscriptionLink{}
	for rows.Next() {
		var l SubscriptionLink
		var created, updated string
		if err := rows.Scan(&l.AccountID, &l.Email, &l.SubscriptionID, &created, &updated); err != nil {
			return nil, fmt.Errorf("구독 연결 행 읽기 실패: %w", err)
		}
		if l.CreatedAt, err = clock.Parse(created); err != nil {
			return nil, fmt.Errorf("account_subscriptions.created_at 파싱 실패: %w", err)
		}
		if l.UpdatedAt, err = clock.Parse(updated); err != nil {
			return nil, fmt.Errorf("account_subscriptions.updated_at 파싱 실패: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("구독 연결 목록 조회 실패: %w", err)
	}
	return out, nil
}
