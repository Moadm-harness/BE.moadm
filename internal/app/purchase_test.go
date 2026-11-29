package app_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPresetAC08_PurchaseFree_Paid(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 0, makeZip(t, "free"))

	r := e.purchaseResponse(buyer, p.PresetID)
	expectStatus(t, r, http.StatusCreated)
	var raw map[string]json.RawMessage
	r.decode(t, &raw)
	if v, ok := raw["paddleTransactionId"]; !ok || string(v) != "null" {
		t.Errorf("paddleTransactionId = %s (present %v), want null", v, ok)
	}
	var got purchaseView
	r.decode(t, &got)
	if got.PurchaseID == "" || got.Status != "paid" || got.AmountKrw != 0 || got.PresetID != p.PresetID {
		t.Errorf("purchase = %+v, want a paid 0 KRW purchase of %s", got, p.PresetID)
	}
	if n := e.payment.callCount(); n != 0 {
		t.Errorf("payment provider called %d times for a free preset, want 0", n)
	}
}

func TestPresetAC09_PurchasePaid_PendingWithTransaction(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 15000, makeZip(t, "paid"))
	expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"priceKrw": 20000}), http.StatusOK)

	got := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if got.Status != "pending" || got.AmountKrw != 20000 {
		t.Errorf("purchase = %+v, want pending with the current price 20000", got)
	}
	if got.PaddleTransactionID == nil || *got.PaddleTransactionID == "" {
		t.Errorf("paddleTransactionId is empty, want the provider transaction id")
	}
	if n := e.payment.callCount(); n != 1 {
		t.Errorf("payment provider called %d times, want 1", n)
	}
}

func TestPresetEC17_RepurchasePaid(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 0, makeZip(t, "free"))
	e.purchase(buyer, p.PresetID, http.StatusCreated)
	expectError(t, e.purchaseResponse(buyer, p.PresetID), http.StatusConflict, "ALREADY_PURCHASED")
}

func TestPresetEC18_RepurchasePending_ReturnsExisting(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 9900, makeZip(t, "paid"))
	first := e.purchase(buyer, p.PresetID, http.StatusCreated)

	again := e.purchase(buyer, p.PresetID, http.StatusOK)
	if again.PurchaseID != first.PurchaseID || again.Status != "pending" {
		t.Errorf("second purchase = %+v, want the existing pending purchase %s", again, first.PurchaseID)
	}
	if got := e.myPurchases(buyer); len(got) != 1 {
		t.Errorf("purchases = %d, want 1", len(got))
	}
	if n := e.payment.callCount(); n != 1 {
		t.Errorf("payment provider called %d times, want 1", n)
	}
}

func TestPresetEC19_OwnPreset(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.publishPreset(seller, admin, 0, makeZip(t, "own"))
	expectError(t, e.purchaseResponse(seller, p.PresetID), http.StatusForbidden, "OWN_PRESET")
}

func TestPresetEC20_PaymentCreateFails(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 5000, makeZip(t, "paid"))
	e.payment.setFail(true)

	expectError(t, e.purchaseResponse(buyer, p.PresetID), http.StatusBadGateway, "PAYMENT_ERROR")
	if got := e.myPurchases(buyer); len(got) != 0 {
		t.Errorf("purchases = %+v after the provider failure, want none", got)
	}
}
