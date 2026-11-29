package paddle_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const txnAPIKey = "pdl_sdbx_apikey_test_0123456789"

func newTxnClient(srv *httptest.Server) *paddle.Client {
	return paddle.NewClient(paddle.Config{APIKey: txnAPIKey, BaseURL: srv.URL, HTTPClient: srv.Client()})
}

func TestCreateTransaction_RequestFormat(t *testing.T) {
	fake, srv := paddletest.NewServer(txnAPIKey)
	defer srv.Close()
	c := newTxnClient(srv)

	title := strings.Repeat("가", 160)
	id, err := c.CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p-1", Title: title, AmountKrw: 15000})
	if err != nil {
		t.Fatalf("CreateTransaction error = %v", err)
	}
	second, err := c.CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p-2", Title: "짧은 제목", AmountKrw: 980})
	if err != nil {
		t.Fatalf("CreateTransaction error = %v", err)
	}
	if !paddle.ValidTransactionID(id) || id == second {
		t.Errorf("transaction ids = %q, %q, want two different txn_ ids", id, second)
	}
	reqs := fake.Transactions()
	if len(reqs) != 2 {
		t.Fatalf("fake got %d transactions, want 2", len(reqs))
	}
	r := reqs[0]
	if r.ID != id || r.Authorization != "Bearer "+txnAPIKey || r.PaddleVersion != "1" {
		t.Errorf("transaction = %q, headers = %q / %q", r.ID, r.Authorization, r.PaddleVersion)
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
	if n := fake.TotalCalls(); n != 0 {
		t.Errorf("subscription calls = %d, want 0 for transactions", n)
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
			srv := httptest.NewServer(h)
			defer srv.Close()
			_, err := newTxnClient(srv).CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000})
			if err == nil {
				t.Fatalf("CreateTransaction succeeded, want an error")
			}
			if strings.Contains(err.Error(), "secret detail") || strings.Contains(err.Error(), txnAPIKey) {
				t.Errorf("error %q leaks the response detail or the API key", err)
			}
		})
	}
	t.Run("error_code_is_kept", func(t *testing.T) {
		srv := httptest.NewServer(cases["status_400"])
		defer srv.Close()
		_, err := newTxnClient(srv).CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000})
		if err == nil || !strings.Contains(err.Error(), "invalid_field") {
			t.Errorf("error = %v, want the Paddle error code", err)
		}
	})
}

func TestFakeTransactions_RejectsBadRequests(t *testing.T) {
	fake, srv := paddletest.NewServer(txnAPIKey)
	defer srv.Close()
	send := func(auth, body string) int {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/transactions", strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := send("", `{}`); code != http.StatusUnauthorized {
		t.Errorf("no auth = %d, want 401", code)
	}
	if code := send("Bearer other-key", `{}`); code != http.StatusUnauthorized {
		t.Errorf("wrong key = %d, want 401", code)
	}
	if code := send("Bearer "+txnAPIKey, `{"items":[]}`); code != http.StatusBadRequest {
		t.Errorf("no items = %d, want 400", code)
	}
	fake.SetTransactionResponseCode(http.StatusServiceUnavailable)
	if _, err := newTxnClient(srv).CreateTransaction(context.Background(), purchase.PaymentRequest{PurchaseID: "p", Title: "t", AmountKrw: 1000}); err == nil {
		t.Errorf("CreateTransaction succeeded while the fake fails")
	}
	if n := len(fake.Transactions()); n != 0 {
		t.Errorf("fake kept %d transactions, want 0", n)
	}
}
