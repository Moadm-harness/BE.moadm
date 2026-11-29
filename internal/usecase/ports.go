package usecase

import (
	"context"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
)

// AccountRepository stores accounts.
type AccountRepository interface {
	Create(ctx context.Context, a account.Account) error
	FindByEmail(ctx context.Context, email string) (account.Account, error)
	Exists(ctx context.Context, id string) (bool, error)
	IsAdmin(ctx context.Context, id string) (bool, error)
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
