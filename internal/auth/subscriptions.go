package auth

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// SubscriptionLink is one account_subscriptions row with the account email.
// Why: /mcp no longer reads this table; it stays only as the input of `subscription backfill` until it is dropped.
type SubscriptionLink struct {
	AccountID      string
	Email          string
	SubscriptionID string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SQLiteSubscriptionStore reads the legacy account ↔ subscription links in the account_subscriptions table.
type SQLiteSubscriptionStore struct {
	db *sql.DB
}

// NewSQLiteSubscriptionStore returns a store using db, which must already hold the app migrations.
func NewSQLiteSubscriptionStore(db *sql.DB) *SQLiteSubscriptionStore {
	return &SQLiteSubscriptionStore{db: db}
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
