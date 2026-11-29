package paddle_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const (
	secret = "pdl_ntfset_test_secret_0123456789abcdef"
	apiKey = "pdl_sdbx_apikey_test_0123456789"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

var now = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func newClient(t *testing.T, base string) *paddle.Client {
	t.Helper()
	c, err := paddle.New(paddle.Config{APIKey: apiKey, WebhookSecret: secret, APIBase: base}, fixedClock{now: now})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestNew_Validation(t *testing.T) {
	cases := map[string]paddle.Config{
		"empty_key":        {APIKey: " ", WebhookSecret: secret, APIBase: "https://api.paddle.com"},
		"empty_secret":     {APIKey: apiKey, APIBase: "https://api.paddle.com"},
		"http_remote_base": {APIKey: apiKey, WebhookSecret: secret, APIBase: "http://api.paddle.com"},
		"no_base":          {APIKey: apiKey, WebhookSecret: secret},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := paddle.New(cfg, fixedClock{now: now}); err == nil {
				t.Errorf("New accepted %+v", cfg)
			}
		})
	}
	for _, base := range []string{"https://api.paddle.com", "https://sandbox-api.paddle.com/", "http://127.0.0.1:8090", "http://localhost:1"} {
		if _, err := paddle.New(paddle.Config{APIKey: apiKey, WebhookSecret: secret, APIBase: base}, fixedClock{now: now}); err != nil {
			t.Errorf("New(%s) error = %v", base, err)
		}
	}
}

func TestParseWebhook_ValidSignature(t *testing.T) {
	c := newClient(t, "https://api.paddle.com")
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	ev, err := c.ParseWebhook(paddletest.Sign(secret, now, body), body)
	if err != nil {
		t.Fatalf("ParseWebhook error = %v", err)
	}
	if ev != (purchase.PaymentEvent{ID: "evt_01", Kind: purchase.EventPaid, TransactionID: "txn_01hv8wptq8987qeep44cyrewp9"}) {
		t.Errorf("event = %+v", ev)
	}
}

func TestParseWebhook_SignatureRules(t *testing.T) {
	c := newClient(t, "https://api.paddle.com")
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	good := paddletest.Sign(secret, now, body)
	ts := strconv.FormatInt(now.Unix(), 10)
	h1 := strings.TrimPrefix(good, "ts="+ts+";h1=")
	cases := map[string]struct {
		header string
		body   []byte
	}{
		"missing_header":          {"", body},
		"body_changed":            {good, append(append([]byte{}, body...), ' ')},
		"body_reserialized":       {good, []byte(strings.ReplaceAll(string(body), `":"`, `": "`))},
		"wrong_secret":            {paddletest.Sign(secret+"x", now, body), body},
		"older_than_5_minutes":    {paddletest.Sign(secret, now.Add(-5*time.Minute-time.Second), body), body},
		"more_than_5_min_ahead":   {paddletest.Sign(secret, now.Add(5*time.Minute+time.Second), body), body},
		"no_ts":                   {"h1=" + h1, body},
		"no_h1":                   {"ts=" + ts, body},
		"ts_not_number":           {"ts=abc;h1=" + h1, body},
		"ts_negative":             {"ts=-" + ts + ";h1=" + h1, body},
		"two_ts":                  {"ts=" + ts + ";ts=" + ts + ";h1=" + h1, body},
		"part_without_equals":     {"ts=" + ts + ";h1", body},
		"h1_not_hex":              {"ts=" + ts + ";h1=zz" + h1[2:], body},
		"h1_truncated":            {"ts=" + ts + ";h1=" + h1[:40], body},
		"other_scheme_only":       {"ts=" + ts + ";v1=" + h1, body},
		"signature_for_other_ts":  {"ts=" + strconv.FormatInt(now.Unix()-1, 10) + ";h1=" + h1, body},
		"garbage":                 {"not a signature", body},
		"very_long_ts":            {"ts=1234567890123456789;h1=" + h1, body},
		"signature_of_empty_body": {paddletest.Sign(secret, now, nil), body},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := c.ParseWebhook(tc.header, tc.body); !errors.Is(err, purchase.ErrInvalidSignature) {
				t.Errorf("ParseWebhook(%q) error = %v, want ErrInvalidSignature", tc.header, err)
			}
		})
	}
}

func TestParseWebhook_ToleranceEdgesAndRotation(t *testing.T) {
	c := newClient(t, "https://api.paddle.com")
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	for _, at := range []time.Time{now.Add(-5 * time.Minute), now.Add(5 * time.Minute)} {
		if _, err := c.ParseWebhook(paddletest.Sign(secret, at, body), body); err != nil {
			t.Errorf("signature at %v error = %v, want accepted", at.Sub(now), err)
		}
	}
	good := paddletest.Sign(secret, now, body)
	ts := strconv.FormatInt(now.Unix(), 10)
	h1 := strings.TrimPrefix(good, "ts="+ts+";h1=")
	rotated := "ts=" + ts + ";h1=" + strings.Repeat("0", 64) + "; h1=" + h1
	if _, err := c.ParseWebhook(rotated, body); err != nil {
		t.Errorf("header with an old and a new h1 error = %v, want accepted", err)
	}
}

func TestParseWebhook_EventMapping(t *testing.T) {
	c := newClient(t, "https://api.paddle.com")
	const txn = "txn_01hv8wptq8987qeep44cyrewp9"
	cases := []struct {
		name string
		body []byte
		want purchase.PaymentEvent
	}{
		{"completed", paddletest.TransactionCompleted("evt_1", txn), purchase.PaymentEvent{ID: "evt_1", Kind: purchase.EventPaid, TransactionID: txn}},
		{"refund_created_approved", paddletest.Adjustment("evt_2", "adjustment.created", txn, "refund", "approved"), purchase.PaymentEvent{ID: "evt_2", Kind: purchase.EventRefunded, TransactionID: txn}},
		{"refund_updated_approved", paddletest.Adjustment("evt_3", "adjustment.updated", txn, "refund", "approved"), purchase.PaymentEvent{ID: "evt_3", Kind: purchase.EventRefunded, TransactionID: txn}},
		{"refund_pending_approval", paddletest.Adjustment("evt_4", "adjustment.created", txn, "refund", "pending_approval"), purchase.PaymentEvent{ID: "evt_4", Kind: purchase.EventIgnored}},
		{"refund_rejected", paddletest.Adjustment("evt_5", "adjustment.updated", txn, "refund", "rejected"), purchase.PaymentEvent{ID: "evt_5", Kind: purchase.EventIgnored}},
		{"refund_reversed", paddletest.Adjustment("evt_6", "adjustment.updated", txn, "refund", "reversed"), purchase.PaymentEvent{ID: "evt_6", Kind: purchase.EventIgnored}},
		{"credit_approved", paddletest.Adjustment("evt_7", "adjustment.created", txn, "credit", "approved"), purchase.PaymentEvent{ID: "evt_7", Kind: purchase.EventIgnored}},
		{"transaction_paid", []byte(`{"event_id":"evt_8","event_type":"transaction.paid","data":{"id":"` + txn + `"}}`), purchase.PaymentEvent{ID: "evt_8", Kind: purchase.EventIgnored}},
		{"unknown_type", []byte(`{"event_id":"evt_9","event_type":"subscription.created","data":{"id":"sub_1"}}`), purchase.PaymentEvent{ID: "evt_9", Kind: purchase.EventIgnored}},
		{"empty_event_id", paddletest.TransactionCompleted("", txn), purchase.PaymentEvent{Kind: purchase.EventIgnored}},
		{"completed_without_id", paddletest.TransactionCompleted("evt_10", ""), purchase.PaymentEvent{ID: "evt_10", Kind: purchase.EventIgnored}},
		{"refund_without_transaction", paddletest.Adjustment("evt_11", "adjustment.created", "", "refund", "approved"), purchase.PaymentEvent{ID: "evt_11", Kind: purchase.EventIgnored}},
		{"not_json", []byte("not json"), purchase.PaymentEvent{Kind: purchase.EventIgnored}},
		{"data_not_object", []byte(`{"event_id":"evt_12","event_type":"transaction.completed","data":"x"}`), purchase.PaymentEvent{ID: "evt_12", Kind: purchase.EventIgnored}},
		{"no_data", []byte(`{"event_id":"evt_13","event_type":"transaction.completed"}`), purchase.PaymentEvent{ID: "evt_13", Kind: purchase.EventIgnored}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.ParseWebhook(paddletest.Sign(secret, now, tc.body), tc.body)
			if err != nil {
				t.Fatalf("ParseWebhook error = %v", err)
			}
			if got != tc.want {
				t.Errorf("event = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCreateTransaction_RequestFormat(t *testing.T) {
	stub := paddletest.NewHandler()
	ts := httptest.NewServer(stub)
	defer ts.Close()
	c := newClient(t, ts.URL)

	title := strings.Repeat("가", 160)
	id, err := c.CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p-1", Title: title, AmountKrw: 15000})
	if err != nil {
		t.Fatalf("CreateTransaction error = %v", err)
	}
	second, err := c.CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p-2", Title: "짧은 제목", AmountKrw: 980})
	if err != nil {
		t.Fatalf("CreateTransaction error = %v", err)
	}
	if !paddle.TransactionIDPattern.MatchString(id) || id == second {
		t.Errorf("transaction ids = %q, %q, want two different txn_ ids", id, second)
	}
	reqs := stub.Requests()
	if len(reqs) != 2 {
		t.Fatalf("stub got %d requests, want 2", len(reqs))
	}
	r := reqs[0]
	if r.Authorization != "Bearer "+apiKey || r.PaddleVersion != "1" {
		t.Errorf("headers = %q / %q", r.Authorization, r.PaddleVersion)
	}
	item := r.Body.Items[0]
	if r.Body.CurrencyCode != "KRW" || item.Price.UnitPrice.Amount != "15000" || item.Price.UnitPrice.CurrencyCode != "KRW" ||
		item.Quantity != 1 || item.Price.Product.TaxCategory != "standard" || r.Body.CustomData["purchase_id"] != "p-1" ||
		!strings.Contains(item.Price.Description, "p-1") {
		t.Errorf("request body = %+v", r.Body)
	}
	if n := len([]rune(item.Price.Name)); n != 150 {
		t.Errorf("price name has %d runes, want 150", n)
	}
	if item.Price.Product.Name != strings.Repeat("가", 160) {
		t.Errorf("product name = %q, want the whole title", item.Price.Product.Name)
	}
}

func TestCreateTransaction_Failures(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"status_400": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"request_error","code":"invalid_field","detail":"secret detail"}}`))
		},
		"status_500": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"no_id": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"data":{}}`))
		},
		"bad_id":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"data":{"id":"txn_<script>"}}`)) },
		"not_json": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) },
		"redirect_away": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/", http.StatusFound)
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(h)
			defer ts.Close()
			_, err := newClient(t, ts.URL).CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000})
			if err == nil {
				t.Fatalf("CreateTransaction succeeded, want an error")
			}
			if strings.Contains(err.Error(), "secret detail") || strings.Contains(err.Error(), apiKey) {
				t.Errorf("error %q leaks the response detail or the API key", err)
			}
		})
	}
	t.Run("error_code_is_kept", func(t *testing.T) {
		ts := httptest.NewServer(cases["status_400"])
		defer ts.Close()
		_, err := newClient(t, ts.URL).CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000})
		if err == nil || !strings.Contains(err.Error(), "invalid_field") {
			t.Errorf("error = %v, want the Paddle error code", err)
		}
	})
}

func TestStubHandler_RejectsBadRequests(t *testing.T) {
	stub := paddletest.NewHandler()
	ts := httptest.NewServer(stub)
	defer ts.Close()
	send := func(auth, body string) int {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL+"/transactions", strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := send("", `{}`); code != http.StatusUnauthorized {
		t.Errorf("no auth = %d, want 401", code)
	}
	if code := send("Bearer k", `{"items":[]}`); code != http.StatusBadRequest {
		t.Errorf("no items = %d, want 400", code)
	}
	stub.FailWith(http.StatusServiceUnavailable)
	c := newClient(t, ts.URL)
	if _, err := c.CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000}); err == nil {
		t.Errorf("CreateTransaction succeeded while the stub fails")
	}
}
