package app_test

import (
	"net/http"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

func TestSubAC07_Webhook_PaymentAndSubscriptionShareTheURL(t *testing.T) {
	_, ts := paddletest.NewServer(testPaddleAPIKey)
	defer ts.Close()
	e := newEnv(t, withSubscription())
	e.cfg.PaddleBaseURL = ts.URL
	e.rebuild()
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 15000, makeZip(t, "paid"))
	pur := e.purchase(buyer, p.PresetID, http.StatusCreated)

	expectWebhookOK(t, e.sendWebhook(paddletest.TransactionCompleted("evt_pay_1", *pur.PaddleTransactionID)))
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "paid" {
		t.Errorf("purchase status = %q after transaction.completed, want paid", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
		t.Errorf("subscription_webhook_events rows after a payment event = %d, want 0", n)
	}

	subscriber := e.newAccountWithoutSubscription()
	expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_sub_1", "subscription.created", paddleStart, subscriptionData("sub_1", subscriber.ID, "active", testMonthlyPrice))))
	if sub := e.subscriptionOf(subscriber); sub == nil || sub.Status != "active" {
		t.Errorf("subscription = %+v, want active", sub)
	}
	if got := e.eventResult("evt_sub_1"); got != "processed" {
		t.Errorf("subscription event result = %q, want processed", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM webhook_events WHERE event_id = ?`, "evt_sub_1"); n != 0 {
		t.Errorf("webhook_events rows of the subscription event = %d, want 0", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM webhook_events`); n != 1 {
		t.Errorf("webhook_events rows = %d, want 1 (the payment event)", n)
	}
}
