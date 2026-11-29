package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

const maxPurchaseAttempts = 2

var errActiveVanished = errors.New("purchase conflicted with an active purchase that is gone")

// Why: attempt returns this to ask Create for one more run; final is the answer when no run is left.
type retryPurchase struct{ final error }

func (e *retryPurchase) Error() string { return "retry purchase: " + e.final.Error() }

func (e *retryPurchase) Unwrap() error { return e.final }

// PurchaseUsecase buys presets and lists an account's purchases.
type PurchaseUsecase struct {
	presets   PresetRepository
	purchases PurchaseRepository
	payment   PaymentProvider
	clock     clock.Clock
	rand      io.Reader
}

// NewPurchaseUsecase returns a PurchaseUsecase.
func NewPurchaseUsecase(presets PresetRepository, purchases PurchaseRepository, payment PaymentProvider, c clock.Clock, rand io.Reader) *PurchaseUsecase {
	return &PurchaseUsecase{presets: presets, purchases: purchases, payment: payment, clock: c, rand: rand}
}

// Create buys a public preset at its current price. created is false when an existing pending purchase is returned.
// A free preset is paid at once; a paid one gets a payment transaction and stays pending until the webhook.
func (u *PurchaseUsecase) Create(ctx context.Context, buyerID, presetID string) (_ purchase.Purchase, created bool, _ error) {
	id, err := token.NewUUID(u.rand)
	if err != nil {
		return purchase.Purchase{}, false, fmt.Errorf("새 구매 ID 생성 실패: %w", err)
	}
	for attempt := 1; ; attempt++ {
		p, created, err := u.attempt(ctx, id, buyerID, presetID)
		var retry *retryPurchase
		if !errors.As(err, &retry) {
			return p, created, err
		}
		if attempt == maxPurchaseAttempts {
			return purchase.Purchase{}, false, retry.final
		}
	}
}

// Why: the preset can change between the check and the INSERT, so a stale INSERT starts the whole check again, once.
func (u *PurchaseUsecase) attempt(ctx context.Context, id, buyerID, presetID string) (purchase.Purchase, bool, error) {
	pr, err := u.presets.FindPublic(ctx, presetID)
	if err != nil {
		return purchase.Purchase{}, false, fmt.Errorf("구매할 프리셋 조회 실패: %w", err)
	}
	if pr.SellerID == buyerID {
		return purchase.Purchase{}, false, purchase.ErrOwnPreset
	}
	if p, found, err := u.active(ctx, presetID, buyerID); found || err != nil {
		return p, false, err
	}
	now := u.clock.Now()
	p := purchase.Purchase{ID: id, PresetID: pr.ID, BuyerID: buyerID, SellerID: pr.SellerID, AmountKrw: pr.PriceKrw, CreatedAt: now}
	if pr.PriceKrw == 0 {
		p.Status, p.PaidAt = purchase.StatusPaid, now
	} else {
		txn, err := u.payment.CreateTransaction(ctx, purchase.PaymentRequest{PurchaseID: id, Title: pr.Title, AmountKrw: pr.PriceKrw})
		switch {
		case errors.Is(err, purchase.ErrPaymentDisabled):
			return purchase.Purchase{}, false, err
		case err != nil:
			return purchase.Purchase{}, false, fmt.Errorf("%w: %w", purchase.ErrPaymentFailed, err)
		}
		p.Status, p.TransactionID = purchase.StatusPending, txn
	}
	err = u.purchases.Insert(ctx, p)
	switch {
	case err == nil:
		return p, true, nil
	case errors.Is(err, purchase.ErrPresetChanged):
		return purchase.Purchase{}, false, &retryPurchase{final: purchase.ErrPresetChanged}
	case errors.Is(err, purchase.ErrActiveExists):
		existing, found, err := u.active(ctx, presetID, buyerID)
		if found || err != nil {
			return existing, false, err
		}
		return purchase.Purchase{}, false, &retryPurchase{final: errActiveVanished}
	}
	return purchase.Purchase{}, false, fmt.Errorf("구매 저장 실패: %w", err)
}

func (u *PurchaseUsecase) active(ctx context.Context, presetID, buyerID string) (purchase.Purchase, bool, error) {
	p, found, err := u.purchases.FindActive(ctx, presetID, buyerID)
	switch {
	case err != nil:
		return purchase.Purchase{}, false, fmt.Errorf("진행 중인 구매 조회 실패: %w", err)
	case !found:
		return purchase.Purchase{}, false, nil
	case p.Status == purchase.StatusPaid:
		return purchase.Purchase{}, false, purchase.ErrAlreadyPurchased
	}
	return p, true, nil
}

// ListMine returns a page of the buyer's purchases, refunded ones included.
func (u *PurchaseUsecase) ListMine(ctx context.Context, buyerID string, page preset.Page) ([]purchase.Purchase, *preset.Cursor, error) {
	items, err := u.purchases.ListByBuyer(ctx, buyerID, peek(page))
	if err != nil {
		return nil, nil, fmt.Errorf("내 구매 목록 조회 실패: %w", err)
	}
	items, next := pageOf(items, page.Limit, func(p purchase.Purchase) preset.Cursor { return preset.Cursor{CreatedAt: p.CreatedAt, ID: p.ID} })
	return items, next, nil
}
