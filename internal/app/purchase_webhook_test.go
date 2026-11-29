package app_test

import (
	"net/http"
	"testing"
)

// pendingPurchase publishes a paid preset and returns a buyer with a pending purchase of it.
func pendingPurchase(t *testing.T, e *testEnv) (buyer account, p myPresetView, pur purchaseView) {
	t.Helper()
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer = e.newAccount()
	p = e.publishPreset(seller, admin, 15000, makeZip(t, "paid"))
	pur = e.purchase(buyer, p.PresetID, http.StatusCreated)
	if pur.PaddleTransactionID == nil || *pur.PaddleTransactionID == "" {
		t.Fatalf("pending purchase has no paddleTransactionId: %+v", pur)
	}
	return buyer, p, pur
}

func TestPresetAC10_WebhookPaid_MarksPaid(t *testing.T) {
	e := newEnv(t)
	buyer, _, pur := pendingPurchase(t, e)

	expectStatus(t, e.sendEvent("evt-paid-1", "paid", *pur.PaddleTransactionID), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "paid" {
		t.Errorf("purchase status = %q, want paid", got)
	}
}

func TestPresetAC13_WebhookRefund_BlocksDownloadAllowsRebuy(t *testing.T) {
	e := newEnv(t)
	buyer, p, pur := pendingPurchase(t, e)
	expectStatus(t, e.sendEvent("evt-paid-1", "paid", *pur.PaddleTransactionID), http.StatusOK)

	expectStatus(t, e.sendEvent("evt-refund-1", "refunded", *pur.PaddleTransactionID), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "refunded" {
		t.Errorf("purchase status = %q, want refunded", got)
	}
	expectError(t, e.download(buyer, p.PresetID), http.StatusForbidden, "FORBIDDEN")

	again := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if again.PurchaseID == pur.PurchaseID {
		t.Errorf("repurchase returned the refunded purchase %s, want a new one", pur.PurchaseID)
	}
}

func TestPresetEC21_InvalidSignature(t *testing.T) {
	e := newEnv(t)
	buyer, _, pur := pendingPurchase(t, e)
	body := webhookPayload("evt-forged-1", "paid", *pur.PaddleTransactionID)

	cases := map[string]string{
		"missing_header":  "",
		"wrong_signature": "fake=" + "00000000000000000000000000000000",
		"other_body_sig":  e.payment.sign(webhookPayload("evt-other", "paid", *pur.PaddleTransactionID)),
	}
	for name, sig := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.webhookResponse(body, sig), http.StatusUnauthorized, "INVALID_SIGNATURE")
		})
	}
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "pending" {
		t.Errorf("purchase status = %q after forged webhooks, want pending", got)
	}
}

func TestPresetEC22_DuplicateOrUnknownEvent(t *testing.T) {
	t.Run("duplicate_event_id", func(t *testing.T) {
		e := newEnv(t)
		buyer, _, pur := pendingPurchase(t, e)
		expectStatus(t, e.sendEvent("evt-dup-1", "paid", *pur.PaddleTransactionID), http.StatusOK)
		expectStatus(t, e.sendEvent("evt-dup-1", "paid", *pur.PaddleTransactionID), http.StatusOK)
		expectStatus(t, e.sendEvent("evt-dup-1", "refunded", *pur.PaddleTransactionID), http.StatusOK)
		if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "paid" {
			t.Errorf("purchase status = %q after replays of evt-dup-1, want paid", got)
		}
	})

	t.Run("unknown_transaction", func(t *testing.T) {
		e := newEnv(t)
		buyer, _, pur := pendingPurchase(t, e)
		expectStatus(t, e.sendEvent("evt-unknown-1", "paid", "txn_not_issued"), http.StatusOK)
		if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "pending" {
			t.Errorf("purchase status = %q after an unknown transaction event, want pending", got)
		}
	})
}
