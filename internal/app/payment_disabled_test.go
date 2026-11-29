package app_test

import (
	"bytes"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

// withPaddleValues rebuilds the handler with no injected payment provider, as a server started with these Paddle values.
func withPaddleValues(e *testEnv, apiKey, webhookSecret string) *testEnv {
	e.t.Helper()
	v := *e
	v.opts.Payment = nil
	v.cfg.PaddleAPIKey, v.cfg.PaddleWebhookSecret = apiKey, webhookSecret
	v.h = app.NewHandler(v.cfg, v.db, v.opts)
	return &v
}

var disabledPaddleValues = map[string]struct{ apiKey, webhookSecret string }{
	"no_paddle_values":    {"", ""},
	"api_key_only":        {testPaddleAPIKey, ""},
	"webhook_secret_only": {"", testPaddleWebhookSecret},
}

func expectPaymentDisabled(t *testing.T, r *response) {
	t.Helper()
	expectError(t, r, http.StatusServiceUnavailable, "PAYMENT_DISABLED")
	if got := r.Header.Get("Retry-After"); got != "" {
		t.Errorf("Retry-After = %q, want empty for a feature turned off by settings", got)
	}
}

func TestPaymentDisabled_PaidPurchaseAnswers503(t *testing.T) {
	for name, values := range disabledPaddleValues {
		t.Run(name, func(t *testing.T) {
			logs := &syncBuffer{}
			e := withPaddleValues(newEnv(t, withLogs(logs)), values.apiKey, values.webhookSecret)
			seller := e.newAccount()
			admin := e.newAdmin()
			buyer := e.newAccount()
			paid := e.publishPreset(seller, admin, 980, makeZip(t, "paid"))

			expectPaymentDisabled(t, e.purchaseResponse(buyer, paid.PresetID))
			if n := e.count(`SELECT COUNT(*) FROM purchases`); n != 0 {
				t.Errorf("purchases = %d, want 0", n)
			}
			if n := e.payment.callCount(); n != 0 {
				t.Errorf("fake payment calls = %d, want 0", n)
			}
			if strings.Contains(logs.String(), "upstream request failed") {
				t.Errorf("a turned-off payment was logged as an upstream failure")
			}
		})
	}
}

func TestPaymentDisabled_FreePresetsStillWork(t *testing.T) {
	e := withPaddleValues(newEnv(t), "", "")
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	file := makeZip(t, "free")
	free := e.publishPreset(seller, admin, 0, file)

	if ids := e.publicIDs(); !slices.Contains(ids, free.PresetID) {
		t.Errorf("public list = %v, want the free preset %s", ids, free.PresetID)
	}
	got := e.purchase(buyer, free.PresetID, http.StatusCreated)
	if got.Status != "paid" || got.PaddleTransactionID != nil {
		t.Errorf("purchase = %+v, want paid without a transaction", got)
	}
	expectZipBody(t, e.download(buyer, free.PresetID), file)
}

func TestPaymentDisabled_WebhookAnswers503WithoutReadingBody(t *testing.T) {
	for name, values := range disabledPaddleValues {
		t.Run(name, func(t *testing.T) {
			e := withPaddleValues(newEnv(t), values.apiKey, values.webhookSecret)
			signed := webhookPayload("evt-off-1", "paid", "txn_fake_1")
			bodies := map[string]struct {
				body []byte
				sig  string
			}{
				"signed_event":  {signed, e.payment.sign(signed)},
				"no_signature":  {[]byte(`{}`), ""},
				"body_over_1mb": {bytes.Repeat([]byte("x"), 1<<20+1), "ts=1;h1=00"},
			}
			for bodyName, tc := range bodies {
				t.Run(bodyName, func(t *testing.T) {
					expectPaymentDisabled(t, e.webhookResponse(tc.body, tc.sig))
				})
			}
			if n := e.count(`SELECT COUNT(*) FROM webhook_events`); n != 0 {
				t.Errorf("recorded events = %d, want 0", n)
			}
		})
	}
}

func TestPaymentDisabled_ServerStartsFromConfigWithoutPaddle(t *testing.T) {
	cfg, err := app.LoadConfig(lookupFrom(validEnv()))
	if err != nil {
		t.Fatalf("LoadConfig(no paddle) error = %v", err)
	}
	e := newEnv(t)
	cfg.StorageDir = e.storageDir
	v := *e
	v.cfg = cfg
	v.opts.Payment = nil
	v.h = app.NewHandler(v.cfg, v.db, v.opts)

	expectStatus(t, v.do(http.MethodGet, "/healthz", "", nil), http.StatusOK)
	expectPaymentDisabled(t, v.webhookResponse([]byte(`{}`), ""))
}

func TestPayment_InjectedProviderIgnoresSettings(t *testing.T) {
	e := newEnv(t)
	e.cfg.PaddleAPIKey, e.cfg.PaddleWebhookSecret = "", ""
	e.rebuild()
	_, _, pur := pendingPurchase(t, e)
	if pur.PaddleTransactionID == nil {
		t.Fatalf("purchase = %+v, want a transaction from the injected provider", pur)
	}
	expectStatus(t, e.sendEvent("evt-injected", "paid", *pur.PaddleTransactionID), http.StatusOK)
}
