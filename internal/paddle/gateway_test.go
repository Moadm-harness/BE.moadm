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

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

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

func newFakePaddleAPI(t *testing.T, status int, response string) *fakePaddleAPI {
	t.Helper()
	f := &fakePaddleAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]json.RawMessage{}
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.requests = append(f.requests, paddleRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), body})
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(f.srv.Close)
	return f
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
	g, err := paddle.NewGateway("test-key", baseURL)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	return g
}

func subscriptionResponse(scheduled, priceID string) string {
	return `{"data":{"id":"sub_1","status":"active","customer_id":"ctm_1",
		"created_at":"2026-11-29T00:00:00Z","updated_at":"2026-11-29T01:00:00Z",
		"current_billing_period":{"starts_at":"2026-11-29T00:00:00Z","ends_at":"2026-12-29T00:00:00Z"},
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

func TestAC09_GatewayCancelAtPeriodEnd(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK,
		subscriptionResponse(`{"action":"cancel","effective_at":"2026-12-29T00:00:00Z","resume_at":null}`, "pri_month"))
	sub, err := newGateway(t, api.srv.URL).CancelAtPeriodEnd(context.Background(), "sub_1")
	if err != nil {
		t.Fatalf("CancelAtPeriodEnd: %v", err)
	}

	req := api.only(t)
	if req.Method != http.MethodPost || req.Path != "/subscriptions/sub_1/cancel" {
		t.Errorf("request = %s %s, want POST /subscriptions/sub_1/cancel", req.Method, req.Path)
	}
	if req.Auth != "Bearer test-key" {
		t.Errorf("Authorization = %q, want Bearer test-key", req.Auth)
	}
	if got := jsonString(t, req.Body["effective_from"]); got != "next_billing_period" {
		t.Errorf("effective_from = %q, want next_billing_period", got)
	}
	if sub.Status != "active" || sub.ScheduledChange == nil || sub.ScheduledChange.Action != "cancel" {
		t.Errorf("subscription = %+v, want active with a cancel scheduled change", sub)
	}
	if sub.ScheduledChange != nil && !sub.ScheduledChange.EffectiveAt.Equal(mustTime(t, "2026-12-29T00:00:00Z")) {
		t.Errorf("EffectiveAt = %v", sub.ScheduledChange.EffectiveAt)
	}
	if !sub.UpdatedAt.Equal(mustTime(t, "2026-11-29T01:00:00Z")) {
		t.Errorf("UpdatedAt = %v, want the Paddle updated_at", sub.UpdatedAt)
	}
}

func TestAC10_GatewayRemoveScheduledChange(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_month"))
	sub, err := newGateway(t, api.srv.URL).RemoveScheduledChange(context.Background(), "sub_1")
	if err != nil {
		t.Fatalf("RemoveScheduledChange: %v", err)
	}

	req := api.only(t)
	if req.Method != http.MethodPatch || req.Path != "/subscriptions/sub_1" {
		t.Errorf("request = %s %s, want PATCH /subscriptions/sub_1", req.Method, req.Path)
	}
	raw, ok := req.Body["scheduled_change"]
	if !ok || string(raw) != "null" {
		t.Errorf("scheduled_change = %s (present %v), want explicit null", raw, ok)
	}
	if sub.ID != "sub_1" || sub.ScheduledChange != nil {
		t.Errorf("subscription = %+v, want sub_1 without scheduled change", sub)
	}
}

func TestAC11_GatewayChangePrice(t *testing.T) {
	api := newFakePaddleAPI(t, http.StatusOK, subscriptionResponse(`null`, "pri_year"))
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

func TestEC16_GatewayWrapsErrorsAsProvider(t *testing.T) {
	const apiError = `{"error":{"type":"api_error","code":"internal_error","detail":"boom","documentation_url":""},"meta":{"request_id":"req_1"}}`
	calls := map[string]func(*paddle.Gateway, context.Context) error{
		"cancel": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.CancelAtPeriodEnd(ctx, "sub_1")
			return err
		},
		"remove scheduled change": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.RemoveScheduledChange(ctx, "sub_1")
			return err
		},
		"change price": func(g *paddle.Gateway, ctx context.Context) error {
			_, err := g.ChangePrice(ctx, "sub_1", "pri_year")
			return err
		},
	}
	for name, call := range calls {
		t.Run(name+" 500", func(t *testing.T) {
			api := newFakePaddleAPI(t, http.StatusInternalServerError, apiError)
			if err := call(newGateway(t, api.srv.URL), context.Background()); !errors.Is(err, paddle.ErrProvider) {
				t.Errorf("error = %v, want ErrProvider", err)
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

	t.Run("connection refused", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		if err := calls["cancel"](newGateway(t, url), context.Background()); !errors.Is(err, paddle.ErrProvider) {
			t.Errorf("error = %v, want ErrProvider", err)
		}
	})
}
