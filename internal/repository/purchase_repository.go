package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const (
	purchaseColumns = `id, preset_id, buyer_id, seller_id, amount_krw, status, paddle_transaction_id, created_at, paid_at, refunded_at`

	// Why: the INSERT checks the preset again with the price read before the payment call, so a preset hidden or
	// repriced in between gives 0 rows instead of a purchase at the old price.
	insertPurchaseSQL = `INSERT INTO purchases (` + purchaseColumns + `)
	     SELECT ?, id, ?, seller_id, price_krw, ?, ?, ?, ?, NULL FROM presets
	     WHERE id = ? AND deleted_at IS NULL AND listed = 1 AND approved_version_id IS NOT NULL AND price_krw = ?`

	listPurchasesFirst = `SELECT ` + purchaseColumns + ` FROM purchases WHERE buyer_id = ?
	     ORDER BY created_at DESC, id DESC LIMIT ?`
	listPurchasesAfter = `SELECT ` + purchaseColumns + ` FROM purchases WHERE buyer_id = ? AND (created_at, id) < (?, ?)
	     ORDER BY created_at DESC, id DESC LIMIT ?`
)

// PurchaseRepository stores purchases and applied webhook events in SQLite.
type PurchaseRepository struct {
	db *sql.DB
}

// NewPurchaseRepository returns a repository backed by db.
func NewPurchaseRepository(db *sql.DB) *PurchaseRepository {
	return &PurchaseRepository{db: db}
}

// Insert stores p when its preset is still public at the price p.AmountKrw.
// It gives purchase.ErrPresetChanged when that check fails and purchase.ErrActiveExists when the buyer already has a pending or paid purchase.
func (r *PurchaseRepository) Insert(ctx context.Context, p purchase.Purchase) error {
	var paidAt any
	if !p.PaidAt.IsZero() {
		paidAt = clock.Format(p.PaidAt)
	}
	res, err := r.db.ExecContext(ctx, insertPurchaseSQL,
		p.ID, p.BuyerID, string(p.Status), nullable(p.TransactionID), clock.Format(p.CreatedAt), paidAt, p.PresetID, p.AmountKrw)
	if isUniqueViolationOn(err, "purchases.preset_id", "purchases.buyer_id") {
		return purchase.ErrActiveExists
	}
	if err != nil {
		return fmt.Errorf("insert purchase: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("insert purchase rows: %w", err)
	}
	if n == 0 {
		return purchase.ErrPresetChanged
	}
	return nil
}

// FindActive returns the buyer's pending or paid purchase of the preset, if there is one.
func (r *PurchaseRepository) FindActive(ctx context.Context, presetID, buyerID string) (purchase.Purchase, bool, error) {
	p, err := scanPurchase(r.db.QueryRowContext(ctx,
		`SELECT `+purchaseColumns+` FROM purchases WHERE preset_id = ? AND buyer_id = ? AND status IN ('pending', 'paid')`,
		presetID, buyerID))
	if errors.Is(err, sql.ErrNoRows) {
		return purchase.Purchase{}, false, nil
	}
	if err != nil {
		return purchase.Purchase{}, false, err
	}
	return p, true, nil
}

// HasPaid reports whether the buyer has a paid purchase of the preset.
func (r *PurchaseRepository) HasPaid(ctx context.Context, buyerID, presetID string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM purchases WHERE buyer_id = ? AND preset_id = ? AND status = 'paid'`, buyerID, presetID).Scan(&n); err != nil {
		return false, fmt.Errorf("check paid purchase: %w", err)
	}
	return n > 0, nil
}

// ListByBuyer returns the buyer's purchases in every state, newest first.
func (r *PurchaseRepository) ListByBuyer(ctx context.Context, buyerID string, page preset.Page) ([]purchase.Purchase, error) {
	var rows *sql.Rows
	var err error
	if page.After == nil {
		rows, err = r.db.QueryContext(ctx, listPurchasesFirst, buyerID, page.Limit)
	} else {
		rows, err = r.db.QueryContext(ctx, listPurchasesAfter, buyerID, clock.Format(page.After.CreatedAt), page.After.ID, page.Limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list purchases: %w", err)
	}
	return collect(rows, scanPurchase)
}

// ApplyPaymentEvent records ev once and moves the purchase of its transaction to the next state, in one transaction.
// An unknown transaction rolls back, so the event is not recorded and Paddle can deliver it again later.
func (r *PurchaseRepository) ApplyPaymentEvent(ctx context.Context, ev purchase.PaymentEvent, at time.Time) (_ purchase.EventOutcome, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin payment event: %w", err)
	}
	defer rollback(tx, &err)
	stamp := clock.Format(at)
	_, err = tx.ExecContext(ctx, `INSERT INTO webhook_events (event_id, received_at) VALUES (?, ?)`, ev.ID, stamp)
	if isUniqueViolationOn(err, "webhook_events.event_id") {
		_ = tx.Rollback()
		return purchase.OutcomeDuplicate, nil
	}
	if err != nil {
		return "", fmt.Errorf("record webhook event: %w", err)
	}
	var id, status string
	err = tx.QueryRowContext(ctx, `SELECT id, status FROM purchases WHERE paddle_transaction_id = ?`, ev.TransactionID).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return purchase.OutcomeUnknownTransaction, nil
	}
	if err != nil {
		return "", fmt.Errorf("find purchase by transaction: %w", err)
	}
	outcome := purchase.OutcomeUnchanged
	if next, ok := purchase.Status(status).Next(ev.Kind); ok {
		if _, err = tx.ExecContext(ctx,
			`UPDATE purchases SET status = ?,
			     paid_at = CASE WHEN ? = 'paid' THEN ? ELSE paid_at END,
			     refunded_at = CASE WHEN ? = 'refunded' THEN ? ELSE refunded_at END
			 WHERE id = ? AND status = ?`,
			string(next), string(next), stamp, string(next), stamp, id, status); err != nil {
			return "", fmt.Errorf("update purchase status: %w", err)
		}
		outcome = purchase.OutcomeApplied
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("commit payment event: %w", err)
	}
	return outcome, nil
}

func scanPurchase(row rowScanner) (purchase.Purchase, error) {
	var p purchase.Purchase
	var status, created string
	var txn, paid, refunded sql.NullString
	if err := row.Scan(&p.ID, &p.PresetID, &p.BuyerID, &p.SellerID, &p.AmountKrw, &status, &txn, &created, &paid, &refunded); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return purchase.Purchase{}, err
		}
		return purchase.Purchase{}, fmt.Errorf("select purchase: %w", err)
	}
	p.Status, p.TransactionID = purchase.Status(status), txn.String
	var err error
	if p.CreatedAt, err = parseTime("purchases.created_at", created); err != nil {
		return purchase.Purchase{}, err
	}
	if paid.Valid {
		if p.PaidAt, err = parseTime("purchases.paid_at", paid.String); err != nil {
			return purchase.Purchase{}, err
		}
	}
	if refunded.Valid {
		if p.RefundedAt, err = parseTime("purchases.refunded_at", refunded.String); err != nil {
			return purchase.Purchase{}, err
		}
	}
	return p, nil
}
