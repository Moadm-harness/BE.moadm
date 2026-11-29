package app_test

import (
	"net/http"
	"testing"
)

func TestPresetDownload_PaidBuyerAfterWebhook(t *testing.T) {
	e := newEnv(t)
	buyer, p, pur := pendingPurchase(t, e)
	expectError(t, e.download(buyer, p.PresetID), http.StatusForbidden, "FORBIDDEN")
	expectStatus(t, e.sendEvent("evt-paid", "paid", *pur.PaddleTransactionID), http.StatusOK)
	for range 2 {
		r := e.download(buyer, p.PresetID)
		expectStatus(t, r, http.StatusOK)
		if ct := r.Header.Get("Content-Type"); ct != "application/zip" {
			t.Errorf("Content-Type = %q", ct)
		}
	}
}

func TestPresetDownload_HiddenPresetIsNotFoundForNonBuyers(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	pendingBuyer, refundedBuyer, stranger := e.newAccount(), e.newAccount(), e.newAccount()
	p := e.publishPreset(seller, admin, 2000, makeZip(t, "paid"))
	e.purchase(pendingBuyer, p.PresetID, http.StatusCreated)
	refunded := e.purchase(refundedBuyer, p.PresetID, http.StatusCreated)
	expectStatus(t, e.sendEvent("evt-p", "paid", *refunded.PaddleTransactionID), http.StatusOK)
	expectStatus(t, e.sendEvent("evt-r", "refunded", *refunded.PaddleTransactionID), http.StatusOK)

	for name, acc := range map[string]account{"pending": pendingBuyer, "refunded": refundedBuyer, "stranger": stranger} {
		t.Run("public/"+name, func(t *testing.T) {
			expectError(t, e.download(acc, p.PresetID), http.StatusForbidden, "FORBIDDEN")
		})
	}
	expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"listed": false}), http.StatusOK)
	for name, acc := range map[string]account{"pending": pendingBuyer, "refunded": refundedBuyer, "stranger": stranger} {
		t.Run("unlisted/"+name, func(t *testing.T) {
			expectError(t, e.download(acc, p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
		})
	}
}

func TestPresetDownload_RebuyAfterRefundRestoresDownload(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	file := makeZip(t, "free")
	p := e.publishPreset(seller, admin, 0, file)
	first := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if first.Status != "paid" {
		t.Fatalf("free purchase = %+v", first)
	}
	expectZipBody(t, e.download(buyer, p.PresetID), file)
	if _, err := e.db.Exec(`UPDATE purchases SET status = 'refunded' WHERE id = ?`, first.PurchaseID); err != nil {
		t.Fatal(err)
	}
	expectError(t, e.download(buyer, p.PresetID), http.StatusForbidden, "FORBIDDEN")
	again := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if again.PurchaseID == first.PurchaseID || again.Status != "paid" {
		t.Errorf("rebuy = %+v, want a new paid purchase", again)
	}
	expectZipBody(t, e.download(buyer, p.PresetID), file)
}
