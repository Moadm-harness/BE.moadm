package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
)

type purchaseFixture struct {
	db        *sql.DB
	presets   *repository.PresetRepository
	purchases *repository.PurchaseRepository
	seller    string
}

func newPurchaseFixture(t *testing.T) purchaseFixture {
	t.Helper()
	db := openDB(t)
	return purchaseFixture{db: db, presets: repository.NewPresetRepository(db), purchases: repository.NewPurchaseRepository(db), seller: insertAccount(t, db)}
}

func (f purchaseFixture) publicPreset(t *testing.T, price int64) preset.Preset {
	t.Helper()
	p, v := insertPreset(t, f.presets, f.seller, price)
	if _, err := f.presets.ApproveVersion(context.Background(), v.ID, f.seller, at); err != nil {
		t.Fatalf("ApproveVersion: %v", err)
	}
	return p
}

func newPurchase(p preset.Preset, buyer string, txn string) purchase.Purchase {
	pur := purchase.Purchase{ID: newID(), PresetID: p.ID, BuyerID: buyer, SellerID: p.SellerID, AmountKrw: p.PriceKrw, TransactionID: txn, CreatedAt: at}
	if p.PriceKrw == 0 {
		pur.Status, pur.PaidAt = purchase.StatusPaid, at
	} else {
		pur.Status = purchase.StatusPending
	}
	return pur
}

func TestPurchaseRepository_InsertAfterPriceChange(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer := insertAccount(t, f.db)
	p := f.publicPreset(t, 0)
	price := int64(5000)
	if _, err := f.presets.Update(ctx, p.ID, f.seller, preset.Changes{PriceKrw: &price, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "")); !errors.Is(err, purchase.ErrPresetChanged) {
		t.Fatalf("Insert at the old 0 KRW price error = %v, want ErrPresetChanged", err)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM purchases`).Scan(&n); err != nil || n != 0 {
		t.Errorf("purchases = %d (%v), want 0", n, err)
	}
}

func TestPurchaseRepository_InsertAfterUnlistOrDelete(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer := insertAccount(t, f.db)
	unlisted := f.publicPreset(t, 0)
	listed := false
	if _, err := f.presets.Update(ctx, unlisted.ID, f.seller, preset.Changes{Listed: &listed, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	deleted := f.publicPreset(t, 0)
	if err := f.presets.SoftDelete(ctx, deleted.ID, f.seller, at); err != nil {
		t.Fatal(err)
	}
	for _, p := range []preset.Preset{unlisted, deleted} {
		if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "")); !errors.Is(err, purchase.ErrPresetChanged) {
			t.Errorf("Insert for a hidden preset error = %v, want ErrPresetChanged", err)
		}
	}
}

func TestPurchaseRepository_TellsUniqueConflictsApart(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer, other := insertAccount(t, f.db), insertAccount(t, f.db)
	p := f.publicPreset(t, 1000)
	if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "txn_a")); err != nil {
		t.Fatalf("first Insert: %v", err)
	}

	err := f.purchases.Insert(ctx, newPurchase(p, buyer, "txn_b"))
	if !errors.Is(err, purchase.ErrActiveExists) {
		t.Errorf("second active purchase error = %v, want ErrActiveExists", err)
	}

	err = f.purchases.Insert(ctx, newPurchase(p, other, "txn_a"))
	if err == nil || errors.Is(err, purchase.ErrActiveExists) || errors.Is(err, purchase.ErrPresetChanged) {
		t.Errorf("duplicate transaction id error = %v, want a plain error that is not ErrActiveExists", err)
	}
}

func TestPurchaseRepository_RefundedAllowsNewPurchase(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer := insertAccount(t, f.db)
	p := f.publicPreset(t, 1000)
	if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "txn_1")); err != nil {
		t.Fatal(err)
	}
	if out, err := f.purchases.ApplyPaymentEvent(ctx, purchase.PaymentEvent{ID: "evt_r", Kind: purchase.EventRefunded, TransactionID: "txn_1"}, at); err != nil || out != purchase.OutcomeApplied {
		t.Fatalf("refund = %v, %v", out, err)
	}
	if _, found, err := f.purchases.FindActive(ctx, p.ID, buyer); found || err != nil {
		t.Fatalf("FindActive after refund = %v, %v, want none", found, err)
	}
	if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "txn_2")); err != nil {
		t.Errorf("Insert after refund error = %v, want nil", err)
	}
}

func TestPurchaseRepository_ApplyPaymentEvent(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer := insertAccount(t, f.db)
	p := f.publicPreset(t, 1000)
	pur := newPurchase(p, buyer, "txn_1")
	if err := f.purchases.Insert(ctx, pur); err != nil {
		t.Fatal(err)
	}
	status := func() purchase.Status {
		t.Helper()
		var s string
		if err := f.db.QueryRow(`SELECT status FROM purchases WHERE id = ?`, pur.ID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return purchase.Status(s)
	}
	events := func() int {
		t.Helper()
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM webhook_events`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	steps := []struct {
		ev      purchase.PaymentEvent
		outcome purchase.EventOutcome
		status  purchase.Status
		events  int
	}{
		{purchase.PaymentEvent{ID: "evt_unknown", Kind: purchase.EventPaid, TransactionID: "txn_other"}, purchase.OutcomeUnknownTransaction, purchase.StatusPending, 0},
		{purchase.PaymentEvent{ID: "evt_paid", Kind: purchase.EventPaid, TransactionID: "txn_1"}, purchase.OutcomeApplied, purchase.StatusPaid, 1},
		{purchase.PaymentEvent{ID: "evt_paid", Kind: purchase.EventRefunded, TransactionID: "txn_1"}, purchase.OutcomeDuplicate, purchase.StatusPaid, 1},
		{purchase.PaymentEvent{ID: "evt_paid_again", Kind: purchase.EventPaid, TransactionID: "txn_1"}, purchase.OutcomeUnchanged, purchase.StatusPaid, 2},
		{purchase.PaymentEvent{ID: "evt_refund", Kind: purchase.EventRefunded, TransactionID: "txn_1"}, purchase.OutcomeApplied, purchase.StatusRefunded, 3},
		{purchase.PaymentEvent{ID: "evt_late_paid", Kind: purchase.EventPaid, TransactionID: "txn_1"}, purchase.OutcomeUnchanged, purchase.StatusRefunded, 4},
		{purchase.PaymentEvent{ID: "evt_unknown", Kind: purchase.EventPaid, TransactionID: "txn_other"}, purchase.OutcomeUnknownTransaction, purchase.StatusRefunded, 4},
	}
	for i, s := range steps {
		out, err := f.purchases.ApplyPaymentEvent(ctx, s.ev, at)
		if err != nil || out != s.outcome {
			t.Fatalf("step %d: outcome = %v, %v, want %v", i, out, err, s.outcome)
		}
		if got := status(); got != s.status {
			t.Fatalf("step %d: status = %s, want %s", i, got, s.status)
		}
		if got := events(); got != s.events {
			t.Fatalf("step %d: recorded events = %d, want %d", i, got, s.events)
		}
	}
	var paidAt, refundedAt sql.NullString
	if err := f.db.QueryRow(`SELECT paid_at, refunded_at FROM purchases WHERE id = ?`, pur.ID).Scan(&paidAt, &refundedAt); err != nil || !paidAt.Valid || !refundedAt.Valid {
		t.Errorf("paid_at=%v refunded_at=%v (%v), want both set", paidAt, refundedAt, err)
	}
}

func TestPurchaseRepository_PendingToRefunded(t *testing.T) {
	f := newPurchaseFixture(t)
	ctx := context.Background()
	buyer := insertAccount(t, f.db)
	p := f.publicPreset(t, 1000)
	if err := f.purchases.Insert(ctx, newPurchase(p, buyer, "txn_1")); err != nil {
		t.Fatal(err)
	}
	if out, err := f.purchases.ApplyPaymentEvent(ctx, purchase.PaymentEvent{ID: "evt_r", Kind: purchase.EventRefunded, TransactionID: "txn_1"}, at); err != nil || out != purchase.OutcomeApplied {
		t.Fatalf("refund of a pending purchase = %v, %v", out, err)
	}
	if paid, err := f.purchases.HasPaid(ctx, buyer, p.ID); paid || err != nil {
		t.Errorf("HasPaid after refund = %v, %v", paid, err)
	}
	var paidAt sql.NullString
	if err := f.db.QueryRow(`SELECT paid_at FROM purchases WHERE buyer_id = ?`, buyer).Scan(&paidAt); err != nil || paidAt.Valid {
		t.Errorf("paid_at = %v (%v), want NULL", paidAt, err)
	}
}
