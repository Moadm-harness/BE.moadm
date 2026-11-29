package paddle_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const gatewayKey = "unit-test-gateway-key-91ab"

type paddleRequest struct {
	Method string
	Path   string
	Auth   string
	Body   map[string]json.RawMessage
}

type fakePaddleAPI struct {
	srv      *httptest.Server
	mu       sync.Mutex
	requests []paddleRequest
}

// newFakePaddleAPI answers every request with status and response.
func newFakePaddleAPI(t *testing.T, status int, response string) *fakePaddleAPI {
	t.Helper()
	f := &fakePaddleAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePaddleAPI) record(r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, paddleRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), body})
}

func (f *fakePaddleAPI) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakePaddleAPI) only(t *testing.T) paddleRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) != 1 {
		t.Fatalf("Paddle API calls = %d, want 1", len(f.requests))
	}
	return f.requests[0]
}

func newGateway(t *testing.T, baseURL string) *paddle.Gateway {
	t.Helper()
	g, err := paddle.NewGateway(gatewayKey, baseURL)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	return g
}

func subscriptionResponse(scheduled, priceID, updatedAt string) string {
	return `{"data":{"id":"sub_1","status":"active","customer_id":"ctm_1",
		"created_at":"2026-05-01T00:00:00Z","updated_at":"` + updatedAt + `",
		"current_billing_period":{"starts_at":"2026-05-01T00:00:00Z","ends_at":"2026-06-01T00:00:00Z"},
		"scheduled_change":` + scheduled + `,
		"items":[{"status":"active","quantity":1,"price":{"id":"` + priceID + `"}}],
		"custom_data":null},"meta":{"request_id":"req_1"}}`
}

func jsonString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("field %s is not a JSON string: %v", raw, err)
	}
	return s
}

func TestSubAC09_Gateway_CancelAtPeriodEnd(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK,
		subscriptionResponse(`{"action":"cancel","effective_at":"2026-06-01T00:00:00Z","resume_at":null}`, "pri_month", "2026-05-01T01:00:00Z"))
	sub, err := newGateway(t, api.srv.URL).CancelAtPeriodEnd(context.Background(), "sub_1")
	if err != nil {
		t.Fatalf("CancelAtPeriodEnd: %v", err)
	}
	req := api.only(t)
	if req.Method != http.MethodPost || req.Path != "/subscriptions/sub_1/cancel" {
		t.Errorf("request = %s %s, want POST /subscriptions/sub_1/cancel", req.Method, req.Path)
	}
	if req.Auth != "Bearer "+gatewayKey {
		t.Errorf("Authorization = %q, want the API key as a Bearer token", req.Auth)
	}
	if got := jsonString(t, req.Body["effective_from"]); got != "next_billing_period" {
		t.Errorf("effective_from = %q, want next_billing_period", got)
	}
	if sub.ID != "sub_1" || sub.Status != "active" || sub.ScheduledChange == nil || sub.ScheduledChange.Action != "cancel" ||
		!sub.ScheduledChange.EffectiveAt.Equal(mustTime(t, "2026-06-01T00:00:00Z")) {
		t.Errorf("snapshot = %+v, want active sub_1 with a cancel at 2026-06-01", sub)
	}
	if !sub.UpdatedAt.Equal(mustTime(t, "2026-05-01T01:00:00Z")) {
		t.Errorf("UpdatedAt = %v, want the Paddle updated_at", sub.UpdatedAt)
	}
}

func TestSubAC10_Gateway_RemoveScheduledChange(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_month", "2026-05-01T01:00:00Z"))
	sub, err := newGateway(t, api.srv.URL).RemoveScheduledChange(context.Background(), "sub_1")
	if err != nil {
		t.Fatalf("RemoveScheduledChange: %v", err)
	}
	req := api.only(t)
	if req.Method != http.MethodPatch || req.Path != "/subscriptions/sub_1" {
		t.Errorf("request = %s %s, want PATCH /subscriptions/sub_1", req.Method, req.Path)
	}
	if raw, ok := req.Body["scheduled_change"]; !ok || string(raw) != "null" {
		t.Errorf("scheduled_change = %s (present %v), want an explicit null", raw, ok)
	}
	if sub.ID != "sub_1" || sub.ScheduledChange != nil {
		t.Errorf("snapshot = %+v, want sub_1 without a scheduled change", sub)
	}
}

func TestSubAC11_Gateway_ChangePrice(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_year", "2026-05-01T01:00:00Z"))
	sub, err := newGateway(t, api.srv.URL).ChangePrice(context.Background(), "sub_1", "pri_year")
	if err != nil {
		t.Fatalf("ChangePrice: %v", err)
	}
	req := api.only(t)
	if req.Method != http.MethodPatch || req.Path != "/subscriptions/sub_1" {
		t.Errorf("request = %s %s, want PATCH /subscriptions/sub_1", req.Method, req.Path)
	}
	var items []struct {
		PriceID  string `json:"price_id"`
		Quantity int    `json:"quantity"`
	}
	if err := json.Unmarshal(req.Body["items"], &items); err != nil || len(items) != 1 || items[0].PriceID != "pri_year" || items[0].Quantity != 1 {
		t.Errorf("items = %s, want [{price_id pri_year, quantity 1}]", req.Body["items"])
	}
	if got := jsonString(t, req.Body["proration_billing_mode"]); got != "prorated_next_billing_period" {
		t.Errorf("proration_billing_mode = %q, want prorated_next_billing_period", got)
	}
	if len(sub.PriceIDs) != 1 || sub.PriceIDs[0] != "pri_year" {
		t.Errorf("PriceIDs = %v, want [pri_year]", sub.PriceIDs)
	}
}

func TestGateway_GetSubscription(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_month", "2026-05-01T01:00:00Z"))
	sub, err := newGateway(t, api.srv.URL).GetSubscription(context.Background(), "sub_1")
	if err != nil {
		t.Fatalf("GetSubscription: %v", err)
	}
	req := api.only(t)
	if req.Method != http.MethodGet || req.Path != "/subscriptions/sub_1" {
		t.Errorf("request = %s %s, want GET /subscriptions/sub_1", req.Method, req.Path)
	}
	if req.Auth != "Bearer "+gatewayKey {
		t.Errorf("Authorization = %q, want the API key as a Bearer token", req.Auth)
	}
	if sub.ID != "sub_1" || sub.Status != "active" || sub.CustomerID != "ctm_1" || len(sub.PriceIDs) != 1 || sub.PriceIDs[0] != "pri_month" {
		t.Errorf("snapshot = %+v, want active sub_1 of ctm_1 with pri_month", sub)
	}
	if !sub.UpdatedAt.Equal(mustTime(t, "2026-05-01T01:00:00Z")) {
		t.Errorf("UpdatedAt = %v, want the Paddle updated_at", sub.UpdatedAt)
	}
}

func TestGateway_GetSubscription_FailureIsProviderError(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusNotFound, `{"error":{"type":"request_error","code":"not_found","detail":"gone","documentation_url":""},"meta":{"request_id":"req_1"}}`)
	_, err := newGateway(t, api.srv.URL).GetSubscription(context.Background(), "sub_1")
	if !errors.Is(err, paddle.ErrProvider) {
		t.Errorf("error = %v, want ErrProvider", err)
	}
}

func TestSubEC16_Gateway_FailuresAreProviderErrors(t *testing.T) {
	const apiError = `{"error":{"type":"api_error","code":"internal_error","detail":"boom","documentation_url":""},"meta":{"request_id":"req_1"}}`
	calls := map[string]func(*paddle.Gateway, context.Context) error{
		"cancel": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.CancelAtPeriodEnd(ctx, "sub_1")
			return err
		},
		"remove_scheduled_change": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.RemoveScheduledChange(ctx, "sub_1")
			return err
		},
		"change_price": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.ChangePrice(ctx, "sub_1", "pri_year")
			return err
		},
	}
	for name, call := range calls {
		t.Run(name+"_status_500", func(t *testing.T) {
			api := newFakePaddleAPI(t, http.StatusInternalServerError, apiError)
			if err := call(newGateway(t, api.srv.URL), context.Background()); !errors.Is(err, paddle.ErrProvider) {
				t.Errorf("error = %v, want ErrProvider", err)
			}
		})
		t.Run(name+"_bad_updated_at", func(t *testing.T) {
			api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_year", "not-a-time"))
			if err := call(newGateway(t, api.srv.URL), context.Background()); !errors.Is(err, paddle.ErrProvider) {
				t.Errorf("error = %v, want ErrProvider", err)
			}
		})
		t.Run(name+"_redirect_is_not_followed", func(t *testing.T) {
			api := &fakePaddleAPI{}
			api.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				api.record(r)
				if r.Method != http.MethodGet {
					http.Redirect(w, r, "/subscriptions/sub_1", http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, subscriptionResponse(`null`, "pri_month", "2026-05-01T01:00:00Z"))
			}))
			t.Cleanup(api.srv.Close)
			if err := call(newGateway(t, api.srv.URL), context.Background()); !errors.Is(err, paddle.ErrProvider) {
				t.Errorf("error = %v, want ErrProvider", err)
			}
			if n := api.count(); n != 1 {
				t.Errorf("Paddle API calls = %d, want 1 (the redirect must not be followed)", n)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}))
		t.Cleanup(srv.Close)
		t.Cleanup(func() { close(release) })
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if err := calls["cancel"](newGateway(t, srv.URL), ctx); !errors.Is(err, paddle.ErrProvider) {
			t.Errorf("error = %v, want ErrProvider", err)
		}
	})

	t.Run("connection_refused", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		if err := calls["cancel"](newGateway(t, url), context.Background()); !errors.Is(err, paddle.ErrProvider) {
			t.Errorf("error = %v, want ErrProvider", err)
		}
	})
}
