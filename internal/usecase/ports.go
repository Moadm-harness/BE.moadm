package usecase

import (
	"context"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// AccountRepository stores accounts.
type AccountRepository interface {
	Create(ctx context.Context, a account.Account) error
	FindByEmail(ctx context.Context, email string) (account.Account, error)
	Exists(ctx context.Context, id string) (bool, error)
	IsAdmin(ctx context.Context, id string) (bool, error)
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

// PaddleGateway reads and changes subscriptions through the Paddle API.
type PaddleGateway interface {
	GetSubscription(ctx context.Context, paddleSubscriptionID string) (paddle.Snapshot, error)
	CancelAtPeriodEnd(ctx context.Context, paddleSubscriptionID string) (paddle.Snapshot, error)
	RemoveScheduledChange(ctx context.Context, paddleSubscriptionID string) (paddle.Snapshot, error)
	ChangePrice(ctx context.Context, paddleSubscriptionID, priceID string) (paddle.Snapshot, error)
}

// PresetRepository stores presets and their versions. A method that changes several rows runs in one transaction.
type PresetRepository interface {
	InsertWithVersion(ctx context.Context, p preset.Preset, v preset.Version) error
	InsertVersion(ctx context.Context, sellerID string, v preset.Version) (preset.Detail, error)
	Update(ctx context.Context, id, sellerID string, ch preset.Changes) (preset.Detail, error)
	SoftDelete(ctx context.Context, id, sellerID string, at time.Time) error
	ApproveVersion(ctx context.Context, versionID, reviewerID string, at time.Time) (preset.Version, error)
	RejectVersion(ctx context.Context, versionID, reviewerID, reason string, at time.Time) (preset.Version, error)
	FindByID(ctx context.Context, id string) (preset.Preset, error)
	FindPublic(ctx context.Context, id string) (preset.Preset, error)
	HasPendingVersion(ctx context.Context, presetID string) (bool, error)
	FindReviewVersion(ctx context.Context, versionID string) (preset.Version, error)
	FindVersionOf(ctx context.Context, presetID, versionID string) (preset.Version, error)
	ListPublic(ctx context.Context, page preset.Page) ([]preset.Preset, error)
	ListBySeller(ctx context.Context, sellerID string, page preset.Page) ([]preset.Detail, error)
	ListVersions(ctx context.Context, status preset.Status, page preset.Page) ([]preset.Version, error)
}

// PurchaseRepository stores purchases and the payment webhook events already applied.
type PurchaseRepository interface {
	Insert(ctx context.Context, p purchase.Purchase) error
	FindActive(ctx context.Context, presetID, buyerID string) (purchase.Purchase, bool, error)
	HasPaid(ctx context.Context, buyerID, presetID string) (bool, error)
	ListByBuyer(ctx context.Context, buyerID string, page preset.Page) ([]purchase.Purchase, error)
	ApplyPaymentEvent(ctx context.Context, ev purchase.PaymentEvent, at time.Time) (purchase.EventOutcome, error)
}

// FileStore keeps preset files: Stage writes to temporary storage, Open reads a committed file.
type FileStore interface {
	Stage(ctx context.Context, r io.Reader, maxBytes int64) (preset.StagedFile, error)
	Open(name string) (content io.ReadSeekCloser, modTime time.Time, err error)
}

// RepoFetcher downloads the zip archive of a public GitHub repository.
type RepoFetcher interface {
	Fetch(ctx context.Context, src preset.RepoSource) (io.ReadCloser, error)
}

// PaymentProvider opens payment transactions and verifies payment webhooks.
type PaymentProvider interface {
	CreateTransaction(ctx context.Context, in purchase.PaymentRequest) (transactionID string, err error)
	ParseWebhook(signature string, rawBody []byte) (purchase.PaymentEvent, error)
}
