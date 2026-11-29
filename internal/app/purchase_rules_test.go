package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

// hookPayment runs before on every CreateTransaction call, so a test can change the preset in the middle of a purchase.
type hookPayment struct {
	*fakePayment
	before func(call int)
	calls  atomic.Int32
}

func (p *hookPayment) CreateTransaction(ctx context.Context, in purchase.PaymentRequest) (string, error) {
	call := int(p.calls.Add(1))
	if p.before != nil {
		p.before(call)
	}
	return p.fakePayment.CreateTransaction(ctx, in)
}

func (e *testEnv) usePayment(p *hookPayment) {
	e.opts.Payment = p
	e.rebuild()
}

func TestPurchase_ConcurrentRequests(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	free := e.publishPreset(seller, admin, 0, makeZip(t, "free"))
	paid := e.publishPreset(seller, admin, 3000, makeZip(t, "paid"))
	for round := range concurrencyRounds {
		buyer := e.newAccount()
		var a, b *response
		runConcurrently(func() { a = e.purchaseResponse(buyer, free.PresetID) }, func() { b = e.purchaseResponse(buyer, free.PresetID) })
		if a.Code+b.Code != http.StatusCreated+http.StatusConflict || (a.Code != http.StatusCreated && b.Code != http.StatusCreated) {
			t.Fatalf("round %d free: %s / %s, want one 201 and one 409", round, a, b)
		}
		runConcurrently(func() { a = e.purchaseResponse(buyer, paid.PresetID) }, func() { b = e.purchaseResponse(buyer, paid.PresetID) })
		var pa, pb purchaseView
		a.decode(t, &pa)
		b.decode(t, &pb)
		if a.Code+b.Code != http.StatusCreated+http.StatusOK || pa.PurchaseID != pb.PurchaseID || pa.Status != "pending" {
			t.Fatalf("round %d paid: %s / %s, want 201 and 200 with the same pending purchase", round, a, b)
		}
		if n := e.count(`SELECT COUNT(*) FROM purchases WHERE buyer_id = ?`, buyer.ID); n != 2 {
			t.Fatalf("round %d: purchases = %d, want 2", round, n)
		}
	}
}

func TestPurchase_PriceChangedTwiceGivesPresetChanged(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 1000, makeZip(t, "paid"))
	pay := &hookPayment{fakePayment: e.payment}
	pay.before = func(int) {
		if _, err := e.db.Exec(`UPDATE presets SET price_krw = price_krw + 1000 WHERE id = ?`, p.PresetID); err != nil {
			t.Errorf("change price: %v", err)
		}
	}
	e.usePayment(pay)

	expectError(t, e.purchaseResponse(buyer, p.PresetID), http.StatusConflict, "PRESET_CHANGED")
	if n := int(pay.calls.Load()); n != 2 {
		t.Errorf("CreateTransaction calls = %d, want 2 (one retry)", n)
	}
	if got := e.myPurchases(buyer); len(got) != 0 {
		t.Errorf("purchases = %+v, want none", got)
	}
}

func TestPurchase_PriceChangedOnceRetriesAtNewPrice(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 1000, makeZip(t, "paid"))
	pay := &hookPayment{fakePayment: e.payment}
	pay.before = func(call int) {
		if call == 1 {
			expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"priceKrw": 2500}), http.StatusOK)
		}
	}
	e.usePayment(pay)

	got := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if got.AmountKrw != 2500 || got.Status != "pending" || got.PaddleTransactionID == nil || *got.PaddleTransactionID != "txn_fake_2" {
		t.Errorf("purchase = %+v, want 2500 KRW with the second transaction", got)
	}
	if n := int(pay.calls.Load()); n != 2 {
		t.Errorf("CreateTransaction calls = %d, want 2", n)
	}
}

func TestPurchase_FreePresetRepricedBeforeInsert(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 1000, makeZip(t, "paid"))
	pay := &hookPayment{fakePayment: e.payment}
	pay.before = func(int) {
		if _, err := e.db.Exec(`UPDATE presets SET price_krw = 0 WHERE id = ?`, p.PresetID); err != nil {
			t.Errorf("change price: %v", err)
		}
	}
	e.usePayment(pay)

	got := e.purchase(buyer, p.PresetID, http.StatusCreated)
	if got.AmountKrw != 0 || got.Status != "paid" || got.PaddleTransactionID != nil {
		t.Errorf("purchase = %+v, want a paid 0 KRW purchase after the retry", got)
	}
}

func TestPurchase_UnlistedDuringPaymentIsNotFound(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 1000, makeZip(t, "paid"))
	pay := &hookPayment{fakePayment: e.payment}
	pay.before = func(int) {
		expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"listed": false}), http.StatusOK)
	}
	e.usePayment(pay)

	expectError(t, e.purchaseResponse(buyer, p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
	if n := int(pay.calls.Load()); n != 1 {
		t.Errorf("CreateTransaction calls = %d, want 1", n)
	}
}

func TestPurchase_ListPagesAndKeepsRefunded(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	var ids []string
	for i := range 3 {
		p := e.publishPreset(seller, admin, 1000, makeZip(t, string(rune('a'+i))))
		ids = append(ids, e.purchase(buyer, p.PresetID, http.StatusCreated).PurchaseID)
		e.clock.Advance(time.Second)
	}
	first := e.myPurchases(buyer)
	expectStatus(t, e.sendEvent("evt-refund", "refunded", *first[2].PaddleTransactionID), http.StatusOK)

	type page struct {
		Purchases  []purchaseView `json:"purchases"`
		NextCursor *string        `json:"nextCursor"`
	}
	var p1, p2 page
	r1 := e.do(http.MethodGet, "/v1/account/purchases?limit=2", bearer(buyer.Token), nil)
	expectStatus(t, r1, http.StatusOK)
	r1.decode(t, &p1)
	if len(p1.Purchases) != 2 || p1.NextCursor == nil {
		t.Fatalf("first page = %s", r1)
	}
	r2 := e.do(http.MethodGet, "/v1/account/purchases?limit=2&cursor="+url.QueryEscape(*p1.NextCursor), bearer(buyer.Token), nil)
	expectStatus(t, r2, http.StatusOK)
	r2.decode(t, &p2)
	if len(p2.Purchases) != 1 || p2.NextCursor != nil || p2.Purchases[0].PurchaseID != ids[0] || p2.Purchases[0].Status != "refunded" {
		t.Errorf("second page = %s, want the refunded oldest purchase %s", r2, ids[0])
	}
	if other := e.newAccount(); len(e.myPurchases(other)) != 0 {
		t.Errorf("another account sees purchases")
	}
}

func TestWebhook_BodyOver1MB(t *testing.T) {
	e := newEnv(t)
	body := append([]byte(`{"eventId":"evt-big","kind":"paid","transactionId":"`), []byte(strings.Repeat("x", 1<<20))...)
	expectError(t, e.webhookResponse(body, e.payment.sign(body)), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
	small := webhookPayload("evt-small", "ignored", strings.Repeat("y", 900<<10))
	expectStatus(t, e.webhookResponse(small, e.payment.sign(small)), http.StatusOK)
}

func TestWebhook_IgnoredAndOutOfOrderEvents(t *testing.T) {
	e := newEnv(t)
	buyer, _, pur := pendingPurchase(t, e)
	txn := *pur.PaddleTransactionID
	ignored := [][]byte{[]byte("not json"), webhookPayload("", "paid", txn), webhookPayload("evt-x", "paid", ""), webhookPayload("evt-y", "created", txn)}
	for _, body := range ignored {
		r := e.webhookResponse(body, e.payment.sign(body))
		expectStatus(t, r, http.StatusOK)
		if string(r.Body) != "{}" {
			t.Errorf("webhook body = %s, want {}", r.Body)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM webhook_events`); n != 0 {
		t.Errorf("recorded events = %d after ignored events, want 0", n)
	}
	expectStatus(t, e.sendEvent("evt-refund-first", "refunded", txn), http.StatusOK)
	expectStatus(t, e.sendEvent("evt-paid-late", "paid", txn), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "refunded" {
		t.Errorf("status = %q after refund then paid, want refunded", got)
	}
}

func TestWebhook_UnknownTransactionIsNotRecorded(t *testing.T) {
	e := newEnv(t)
	buyer, _, pur := pendingPurchase(t, e)
	expectStatus(t, e.sendEvent("evt-early", "paid", "txn_later"), http.StatusOK)
	if n := e.count(`SELECT COUNT(*) FROM webhook_events WHERE event_id = ?`, "evt-early"); n != 0 {
		t.Errorf("unknown-transaction event was recorded")
	}
	expectStatus(t, e.sendEvent("evt-early", "paid", *pur.PaddleTransactionID), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "paid" {
		t.Errorf("status = %q after the resent event, want paid", got)
	}
}

func TestWebhook_LogsOnlyIDs(t *testing.T) {
	logs := &syncBuffer{}
	e := newEnv(t, withLogs(logs))
	_, _, pur := pendingPurchase(t, e)
	body := webhookPayload("evt-log-1", "paid", *pur.PaddleTransactionID)
	sig := e.payment.sign(body)
	expectStatus(t, e.webhookResponse(body, sig), http.StatusOK)
	expectStatus(t, e.sendEvent("evt-log-2", "paid", "txn_unknown_1"), http.StatusOK)

	out := logs.String()
	if !strings.Contains(out, "evt-log-1") || !strings.Contains(out, "txn_unknown_1") {
		t.Fatalf("webhook log has no event or transaction id; log = %q", out)
	}
	for name, secret := range map[string]string{"signature": sig, "body": string(body), "webhook_secret": testPaddleWebhookSecret, "api_key": testPaddleAPIKey} {
		if strings.Contains(out, secret) {
			t.Errorf("log contains the %s", name)
		}
	}
}

func TestPurchase_PaymentErrorIsLoggedWithoutSecrets(t *testing.T) {
	logs := &syncBuffer{}
	e := newEnv(t, withLogs(logs))
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 5000, makeZip(t, "paid"))
	e.payment.setFail(true)
	expectError(t, e.purchaseResponse(buyer, p.PresetID), http.StatusBadGateway, "PAYMENT_ERROR")
	out := logs.String()
	if !strings.Contains(out, "upstream request failed") {
		t.Errorf("payment failure was not logged; log = %q", out)
	}
	if strings.Contains(out, testPaddleAPIKey) || strings.Contains(out, buyer.Token) {
		t.Errorf("log contains a secret")
	}
}

func TestPurchase_RealPaddleClientWithStub(t *testing.T) {
	stub := paddletest.NewHandler()
	ts := httptest.NewServer(stub)
	defer ts.Close()
	e := newEnv(t)
	e.opts.Payment = nil
	e.cfg.PaddleAPIBase = ts.URL
	e.rebuild()
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	p := e.publishPreset(seller, admin, 15000, makeZip(t, "paid"))

	pur := e.purchase(buyer, p.PresetID, http.StatusCreated)
	reqs := stub.Requests()
	if len(reqs) != 1 || pur.PaddleTransactionID == nil || *pur.PaddleTransactionID != reqs[0].TransactionID {
		t.Fatalf("purchase = %+v, stub requests = %d", pur, len(reqs))
	}
	if reqs[0].Body.Items[0].Price.UnitPrice.Amount != "15000" || reqs[0].Body.CustomData["purchase_id"] != pur.PurchaseID || reqs[0].Authorization != "Bearer "+testPaddleAPIKey {
		t.Errorf("stub request = %+v", reqs[0])
	}

	body := paddletest.TransactionCompleted("evt_live_1", *pur.PaddleTransactionID)
	expectError(t, e.webhookResponse(body, paddletest.Sign(testPaddleWebhookSecret, e.clock.Now().Add(-10*time.Minute), body)), http.StatusUnauthorized, "INVALID_SIGNATURE")
	expectStatus(t, e.webhookResponse(body, paddletest.Sign(testPaddleWebhookSecret, e.clock.Now(), body)), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "paid" {
		t.Errorf("status = %q after transaction.completed, want paid", got)
	}
	refund := paddletest.Adjustment("evt_live_2", "adjustment.created", *pur.PaddleTransactionID, "refund", "approved")
	expectStatus(t, e.webhookResponse(refund, paddletest.Sign(testPaddleWebhookSecret, e.clock.Now(), refund)), http.StatusOK)
	if got := e.purchaseStatus(buyer, pur.PurchaseID); got != "refunded" {
		t.Errorf("status = %q after the approved refund, want refunded", got)
	}

	stub.FailWith(http.StatusInternalServerError)
	other := e.newAccount()
	expectError(t, e.purchaseResponse(other, p.PresetID), http.StatusBadGateway, "PAYMENT_ERROR")
}
