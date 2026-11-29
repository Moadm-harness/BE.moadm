package usecase

import (
	"context"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// AccountRepository stores accounts.
type AccountRepository interface {
	Create(ctx context.Context, a account.Account) error
	FindByEmail(ctx context.Context, email string) (account.Account, error)
	Exists(ctx context.Context, id string) (bool, error)
}

// VerificationRepository stores email verification tokens. Only token hashes are stored.
type VerificationRepository interface {
	// Add stores a token and keeps the older tokens of the account.
	Add(ctx context.Context, accountID, tokenHash string, createdAt, expiresAt time.Time) error
	Remove(ctx context.Context, tokenHash string) error
	// RemoveOthers drops every token of the account except keepHash.
	RemoveOthers(ctx context.Context, accountID, keepHash string) error
	LatestCreatedAt(ctx context.Context, accountID string) (time.Time, bool, error)
	// Consume verifies the token's account. An unknown or expired token gives account.ErrInvalidVerificationToken.
	Consume(ctx context.Context, tokenHash string, now time.Time) error
}

// KitRepository stores kits. Every lookup is scoped to the owning account.
type KitRepository interface {
	Insert(ctx context.Context, k kit.Kit, limit int) error
	FindByIDAndAccount(ctx context.Context, id, accountID string) (kit.Kit, error)
	ListByAccount(ctx context.Context, accountID string) ([]kit.Summary, error)
	Update(ctx context.Context, id, accountID string, ch kit.Changes) (kit.Kit, error)
	Delete(ctx context.Context, id, accountID string) error
}

// AccountKeyRepository stores the one account key of each account.
type AccountKeyRepository interface {
	GetOrCreate(ctx context.Context, candidate account.Key) (account.Key, error)
	Replace(ctx context.Context, k account.Key) error
	Delete(ctx context.Context, accountID string) error
	FindByAccount(ctx context.Context, accountID string) (account.Key, error)
	FindAccountIDByHash(ctx context.Context, hash string) (string, error)
}

// SubscriptionRepository stores subscriptions. Each Apply method runs in its own transaction.
type SubscriptionRepository interface {
	ApplyEvent(ctx context.Context, ev subscription.Event, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (subscription.Result, error)
	ApplyObservation(ctx context.Context, obs subscription.Observation, version int64, cand subscription.Candidate, decide subscription.DecideFunc) (subscription.Result, error)
	FindValid(ctx context.Context, accountID string) (subscription.Subscription, error)
	FindOwn(ctx context.Context, accountID string) (subscription.Subscription, error)
	FindByPaddleID(ctx context.Context, paddleSubscriptionID string) (subscription.Subscription, error)
}

// PaddleGateway changes subscriptions through the Paddle API.
type PaddleGateway interface {
	CancelAtPeriodEnd(ctx context.Context, paddleSubscriptionID string) (paddle.Snapshot, error)
	RemoveScheduledChange(ctx context.Context, paddleSubscriptionID string) (paddle.Snapshot, error)
	ChangePrice(ctx context.Context, paddleSubscriptionID, priceID string) (paddle.Snapshot, error)
}
