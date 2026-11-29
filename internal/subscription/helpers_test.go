package subscription_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/dbtest"
	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/subscription"
)

const (
	webhookSecret = "test-webhook-secret"
	monthlyPrice  = "pri_month"
	yearlyPrice   = "pri_year"
)

var (
	t0        = time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	periodEnd = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

type gatewayCall struct {
	Op             string
	SubscriptionID string
	PriceID        string
}

type fakeGateway struct {
	mu    sync.Mutex
	calls []gatewayCall
	resp  paddle.Subscription
	err   error
}

func (g *fakeGateway) record(c gatewayCall) (paddle.Subscription, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, c)
	return g.resp, g.err
}

func (g *fakeGateway) CancelAtPeriodEnd(_ context.Context, id string) (paddle.Subscription, error) {
	return g.record(gatewayCall{"cancel", id, ""})
}

func (g *fakeGateway) RemoveScheduledChange(_ context.Context, id string) (paddle.Subscription, error) {
	return g.record(gatewayCall{"remove", id, ""})
}

func (g *fakeGateway) ChangePrice(_ context.Context, id, priceID string) (paddle.Subscription, error) {
	return g.record(gatewayCall{"change", id, priceID})
}

func (g *fakeGateway) Calls() []gatewayCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gatewayCall(nil), g.calls...)
}

type env struct {
	db      *db.DB
	clock   *testClock
	gw      *fakeGateway
	svc     *subscription.Service
	h       *subscription.Handler
	webhook http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		db:    dbtest.Open(t),
		clock: &testClock{now: t0},
		gw:    &fakeGateway{},
	}
	e.svc = subscription.NewService(e.db, subscription.NewCatalog(monthlyPrice, yearlyPrice), e.gw, e.clock.Now)
	e.h = subscription.NewHandler(e.svc)
	e.webhook = subscription.NewWebhookHandler(e.svc, paddle.NewWebhookVerifier(webhookSecret))
	return e
}

func (e *env) addUser(t *testing.T, id string) {
	t.Helper()
	_, err := e.db.ExecContext(context.Background(),
		`INSERT INTO users (id, email, created_at) VALUES (?, ?, ?)`, id, id+"@example.com", t0.UnixMicro())
	if err != nil {
		t.Fatalf("insert user %s: %v", id, err)
	}
}

// paddleSub returns a subscription in the current billing period without a scheduled change.
func paddleSub(subID, userID, status, priceID string) paddle.Subscription {
	start, end := t0, periodEnd
	return paddle.Subscription{
		ID:                 subID,
		CustomerID:         "ctm_" + subID,
		Status:             status,
		PriceIDs:           []string{priceID},
		CurrentPeriodStart: &start,
		CurrentPeriodEnd:   &end,
		CustomUserID:       userID,
		CreatedAt:          t0,
		UpdatedAt:          t0,
	}
}

func scheduled(s paddle.Subscription, action string) paddle.Subscription {
	s.ScheduledChange = &paddle.ScheduledChange{Action: action, EffectiveAt: periodEnd}
	return s
}

// seed stores a subscription through the webhook sync path.
func (e *env) seed(t *testing.T, eventID string, occurredAt time.Time, s paddle.Subscription) {
	t.Helper()
	got, err := e.svc.ProcessWebhook(context.Background(), paddle.Event{
		ID: eventID, Type: "subscription.created", OccurredAt: occurredAt, Subscription: &s,
	})
	if err != nil || got != subscription.ResultProcessed {
		t.Fatalf("seed %s: result = %q, %v, want processed", eventID, got, err)
	}
}

func (e *env) seedUser(t *testing.T, userID string, s paddle.Subscription) {
	t.Helper()
	e.addUser(t, userID)
	e.seed(t, "evt_seed_"+s.ID, t0, s)
}

func serve(h http.HandlerFunc, method, userID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	if userID != "" {
		req = req.WithContext(httpx.WithUserID(req.Context(), userID))
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func expectError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Errorf("error body %q is not JSON: %v", rec.Body.String(), err)
	}
	if body.Error.Code != code {
		t.Errorf("error.code = %q, want %q", body.Error.Code, code)
	}
}

type subView struct {
	Status           string          `json:"status"`
	PlanCode         string          `json:"planCode"`
	Interval         string          `json:"interval"`
	CurrentPeriodEnd *string         `json:"currentPeriodEnd"`
	ScheduledChange  json.RawMessage `json:"scheduledChange"`
}

type changeView struct {
	Action      string `json:"action"`
	EffectiveAt string `json:"effectiveAt"`
}

// decodeSub returns nil when the body is {"subscription": null}.
func decodeSub(t *testing.T, rec *httptest.ResponseRecorder) *subView {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	raw, ok := body["subscription"]
	if !ok {
		t.Fatalf("body %s has no subscription field", rec.Body.String())
	}
	if string(raw) == "null" {
		return nil
	}
	var v subView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("subscription %s: %v", raw, err)
	}
	return &v
}

func (v *subView) change(t *testing.T) *changeView {
	t.Helper()
	if v.ScheduledChange == nil {
		t.Fatal("scheduledChange field is missing, want an object or null")
	}
	if string(v.ScheduledChange) == "null" {
		return nil
	}
	var c changeView
	if err := json.Unmarshal(v.ScheduledChange, &c); err != nil {
		t.Fatalf("scheduledChange %s: %v", v.ScheduledChange, err)
	}
	return &c
}

func (e *env) subscriptionOf(t *testing.T, userID string) *subView {
	t.Helper()
	rec := serve(e.h.GetSubscription, http.MethodGet, userID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET subscription status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	return decodeSub(t, rec)
}

func (e *env) products(t *testing.T, userID string) string {
	t.Helper()
	rec := serve(e.h.ListEntitlements, http.MethodGet, userID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET entitlements status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Products json.RawMessage `json:"products"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("entitlements body %q is not JSON: %v", rec.Body.String(), err)
	}
	return strings.ReplaceAll(string(body.Products), " ", "")
}

func signature(body []byte) string {
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	_, _ = fmt.Fprintf(mac, "%d:", ts)
	mac.Write(body)
	return fmt.Sprintf("ts=%d;h1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func (e *env) postWebhook(body []byte, signatureHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/paddle", strings.NewReader(string(body)))
	if signatureHeader != "" {
		req.Header.Set("Paddle-Signature", signatureHeader)
	}
	rec := httptest.NewRecorder()
	e.webhook.ServeHTTP(rec, req)
	return rec
}

func (e *env) sendSigned(t *testing.T, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	return e.postWebhook(body, signature(body))
}

func eventJSON(eventID, eventType string, occurredAt time.Time, data any) []byte {
	b, _ := json.Marshal(map[string]any{
		"event_id":        eventID,
		"event_type":      eventType,
		"occurred_at":     occurredAt.Format(time.RFC3339Nano),
		"notification_id": "ntf_" + eventID,
		"data":            data,
	})
	return b
}

// subData returns a webhook data object. An empty userID sends custom_data as null.
func subData(subID, userID, status, priceID string) map[string]any {
	d := map[string]any{
		"id":                     subID,
		"status":                 status,
		"customer_id":            "ctm_" + subID,
		"created_at":             t0.Format(time.RFC3339),
		"updated_at":             t0.Format(time.RFC3339),
		"current_billing_period": map[string]any{"starts_at": t0.Format(time.RFC3339), "ends_at": periodEnd.Format(time.RFC3339)},
		"scheduled_change":       nil,
		"items":                  []any{map[string]any{"status": "active", "quantity": 1, "price": map[string]any{"id": priceID}}},
		"custom_data":            nil,
	}
	if userID != "" {
		d["custom_data"] = map[string]any{"user_id": userID}
	}
	return d
}

func (e *env) eventResult(t *testing.T, eventID string) string {
	t.Helper()
	var result string
	err := e.db.QueryRowContext(context.Background(), `SELECT result FROM webhook_events WHERE event_id = ?`, eventID).Scan(&result)
	if err != nil {
		t.Errorf("webhook_events row %s: %v", eventID, err)
	}
	return result
}

func (e *env) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func (e *env) snapshot(t *testing.T, table string) string {
	t.Helper()
	rows, err := e.db.QueryContext(context.Background(), `SELECT * FROM `+table+` ORDER BY 1`)
	if err != nil {
		t.Fatalf("snapshot %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("snapshot %s columns: %v", table, err)
	}
	var sb strings.Builder
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("snapshot %s scan: %v", table, err)
		}
		fmt.Fprintf(&sb, "%v\n", values)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("snapshot %s rows: %v", table, err)
	}
	return sb.String()
}
