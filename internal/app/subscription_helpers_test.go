package app_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// Test Paddle values differ from the real key formats (pdl_live_..., pdl_ntfset_...) on purpose.
const (
	testSubPaddleKey  = "test-paddle-api-key-0001"
	testPaddleHookKey = "test-paddle-hook-key-0002"
	testMonthlyPrice  = "pri_test_month_0003"
	testYearlyPrice   = "pri_test_year_0004"
	webhookPath       = "/v1/webhooks/paddle"
	signatureHeader   = "Paddle-Signature"
)

var (
	paddleStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	paddleEnd   = time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	subRowSeq   atomic.Int64
)

type gatewayCall struct {
	Op             string
	SubscriptionID string
	PriceID        string
}

// fakeGateway stands in for the Paddle API. Every call records itself and returns the reply set last.
type fakeGateway struct {
	mu    sync.Mutex
	calls []gatewayCall
	snap  paddle.Snapshot
	err   error
}

func (g *fakeGateway) reply(snap paddle.Snapshot, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.snap, g.err = snap, err
}

func (g *fakeGateway) record(c gatewayCall) (paddle.Snapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, c)
	return g.snap, g.err
}

func (g *fakeGateway) CancelAtPeriodEnd(_ context.Context, id string) (paddle.Snapshot, error) {
	return g.record(gatewayCall{"cancel", id, ""})
}

func (g *fakeGateway) RemoveScheduledChange(_ context.Context, id string) (paddle.Snapshot, error) {
	return g.record(gatewayCall{"remove", id, ""})
}

func (g *fakeGateway) ChangePrice(_ context.Context, id, priceID string) (paddle.Snapshot, error) {
	return g.record(gatewayCall{"change", id, priceID})
}

func (g *fakeGateway) Calls() []gatewayCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gatewayCall(nil), g.calls...)
}

func withPaddle(gw usecase.PaddleGateway) envOption {
	return func(o *envOptions) { o.paddle = gw }
}

// snapshotOf is a Paddle answer for paddleID in the current period, updated one hour after paddleStart.
func snapshotOf(paddleID, status, priceID string, change *paddle.ScheduledChange) paddle.Snapshot {
	start, end := paddleStart, paddleEnd
	return paddle.Snapshot{
		ID: paddleID, CustomerID: "ctm_" + paddleID, Status: status, PriceIDs: []string{priceID},
		CurrentPeriodStart: &start, CurrentPeriodEnd: &end, ScheduledChange: change,
		CreatedAt: paddleStart, UpdatedAt: paddleStart.Add(time.Hour),
	}
}

// newAccountWithoutSubscription signs up, verifies the email of, and logs in an account that has no subscription row.
func (e *testEnv) newAccountWithoutSubscription() account {
	e.t.Helper()
	email := uniqueEmail()
	r := e.signup(email, testPassword)
	expectStatus(e.t, r, http.StatusCreated)
	var created struct {
		AccountID string `json:"accountId"`
	}
	r.decode(e.t, &created)
	expectStatus(e.t, e.verifyEmail(email), http.StatusOK)
	l := e.login(email, testPassword)
	expectStatus(e.t, l, http.StatusOK)
	var tok struct {
		AccessToken string `json:"accessToken"`
	}
	l.decode(e.t, &tok)
	if created.AccountID == "" || tok.AccessToken == "" {
		e.t.Fatalf("signup/login returned empty accountId or accessToken")
	}
	return account{ID: created.AccountID, Email: email, Token: tok.AccessToken}
}

// storedSub describes a subscription row. Empty fields take a month interval, no scheduled change, and paddleStart.
type storedSub struct {
	paddleID        string
	status          string
	interval        string
	scheduledAction string
	version         time.Time
	createdAt       time.Time
}

// insertSubscription writes the row straight to the table. A failure is reported and the test goes on.
func (e *testEnv) insertSubscription(accountID string, s storedSub) {
	e.t.Helper()
	priceID := testMonthlyPrice
	if s.interval == "" {
		s.interval = "month"
	}
	if s.interval == "year" {
		priceID = testYearlyPrice
	}
	if s.version.IsZero() {
		s.version = paddleStart
	}
	if s.createdAt.IsZero() {
		s.createdAt = paddleStart
	}
	var action, actionAt any
	if s.scheduledAction != "" {
		action, actionAt = s.scheduledAction, clock.Format(paddleEnd)
	}
	id := fmt.Sprintf("7a000000-0000-4000-8000-%012d", subRowSeq.Add(1))
	_, err := e.db.Exec(`INSERT INTO subscriptions (id, account_id, paddle_subscription_id, paddle_customer_id, status, plan_code, price_id,
		billing_interval, current_period_start, current_period_end, scheduled_change_action, scheduled_change_at, paddle_occurred_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'pro', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, accountID, s.paddleID, "ctm_"+s.paddleID, s.status, priceID, s.interval,
		clock.Format(paddleStart), clock.Format(paddleEnd), action, actionAt, s.version.UnixMicro(), clock.Format(s.createdAt), clock.Format(s.createdAt))
	if err != nil {
		e.t.Errorf("insert subscription %s: %v", s.paddleID, err)
	}
}

// subscribedAccount returns a new account with one stored subscription and that subscription's Paddle ID.
func (e *testEnv) subscribedAccount(s storedSub) (account, string) {
	e.t.Helper()
	acc := e.newAccountWithoutSubscription()
	if s.paddleID == "" {
		s.paddleID = "sub_" + acc.ID
	}
	e.insertSubscription(acc.ID, s)
	return acc, s.paddleID
}

// exec runs a statement on the test database. A failure is reported and the test goes on.
func (e *testEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(query, args...); err != nil {
		e.t.Errorf("exec %q: %v", query, err)
	}
}

// tableSnapshot renders every row of table, so a test can check that nothing changed.
func (e *testEnv) tableSnapshot(table string) string {
	e.t.Helper()
	rows, err := e.db.Query(`SELECT * FROM ` + table + ` ORDER BY rowid`)
	if err != nil {
		e.t.Errorf("snapshot %s: %v", table, err)
		return ""
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		e.t.Errorf("snapshot %s columns: %v", table, err)
		return ""
	}
	var sb strings.Builder
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			e.t.Errorf("snapshot %s scan: %v", table, err)
			return ""
		}
		fmt.Fprintf(&sb, "%v\n", values)
	}
	if err := rows.Err(); err != nil {
		e.t.Errorf("snapshot %s rows: %v", table, err)
	}
	return sb.String()
}

func (e *testEnv) eventResult(eventID string) string {
	e.t.Helper()
	var result string
	if err := e.db.QueryRow(`SELECT COALESCE(result, '') FROM webhook_events WHERE event_id = ?`, eventID).Scan(&result); err != nil {
		e.t.Errorf("read webhook_events %s: %v", eventID, err)
	}
	return result
}

// paddleSignature builds a Paddle-Signature header value: ts=<unix>;h1=<HMAC-SHA256 of "<unix>:<body>">.
func paddleSignature(secret string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d:", at.Unix())
	mac.Write(body)
	return fmt.Sprintf("ts=%d;h1=%s", at.Unix(), hex.EncodeToString(mac.Sum(nil)))
}

// postWebhook sends body to the webhook path. An empty signature sends no Paddle-Signature header.
func (e *testEnv) postWebhook(body []byte, signature string) *response {
	if signature == "" {
		return e.do(http.MethodPost, webhookPath, "", body)
	}
	return e.do(http.MethodPost, webhookPath, "", body, signatureHeader, signature)
}

// sendWebhook signs body with the server's webhook key at the real current time, because the SDK allows only 5 seconds of skew.
func (e *testEnv) sendWebhook(body []byte) *response {
	return e.postWebhook(body, paddleSignature(testPaddleHookKey, time.Now(), body))
}

func paddleEvent(eventID, eventType string, occurredAt time.Time, data any) []byte {
	b, err := json.Marshal(map[string]any{
		"event_id":        eventID,
		"event_type":      eventType,
		"occurred_at":     occurredAt.UTC().Format(time.RFC3339Nano),
		"notification_id": "ntf_" + eventID,
		"data":            data,
	})
	if err != nil {
		panic(fmt.Sprintf("marshal webhook event: %v", err))
	}
	return b
}

// subscriptionData is a webhook data object in the current period. An empty accountID sends custom_data as null.
func subscriptionData(subID, accountID, status, priceID string) map[string]any {
	d := map[string]any{
		"id":                     subID,
		"status":                 status,
		"customer_id":            "ctm_" + subID,
		"created_at":             paddleStart.Format(time.RFC3339),
		"updated_at":             paddleStart.Format(time.RFC3339),
		"current_billing_period": map[string]any{"starts_at": paddleStart.Format(time.RFC3339), "ends_at": paddleEnd.Format(time.RFC3339)},
		"scheduled_change":       nil,
		"items":                  []any{map[string]any{"status": "active", "quantity": 1, "price": map[string]any{"id": priceID}}},
		"custom_data":            nil,
	}
	if accountID != "" {
		d["custom_data"] = map[string]any{"account_id": accountID}
	}
	return d
}

type subscriptionView struct {
	Status           string          `json:"status"`
	PlanCode         string          `json:"planCode"`
	Interval         string          `json:"interval"`
	CurrentPeriodEnd *string         `json:"currentPeriodEnd"`
	ScheduledChange  json.RawMessage `json:"scheduledChange"`
}

type scheduledChangeView struct {
	Action      string `json:"action"`
	EffectiveAt string `json:"effectiveAt"`
}

// decodeSubscription returns nil for {"subscription": null}.
func decodeSubscription(t *testing.T, r *response) *subscriptionView {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatalf("body %s is not JSON: %v", r, err)
	}
	raw, ok := body["subscription"]
	if !ok {
		t.Fatalf("body %s has no subscription field", r)
	}
	if string(raw) == "null" {
		return nil
	}
	var v subscriptionView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("subscription %s: %v", raw, err)
	}
	return &v
}

// change returns nil for "scheduledChange": null and fails when the field is missing.
func (v *subscriptionView) change(t *testing.T) *scheduledChangeView {
	t.Helper()
	if v.ScheduledChange == nil {
		t.Fatal("scheduledChange field is missing, want an object or null")
	}
	if string(v.ScheduledChange) == "null" {
		return nil
	}
	var c scheduledChangeView
	if err := json.Unmarshal(v.ScheduledChange, &c); err != nil {
		t.Fatalf("scheduledChange %s: %v", v.ScheduledChange, err)
	}
	return &c
}

func (e *testEnv) subscriptionOf(acc account) *subscriptionView {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/subscription", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusOK)
	return decodeSubscription(e.t, r)
}

// productsOf returns the compact JSON of the account's entitlement products, such as ["ai-kit"].
func (e *testEnv) productsOf(acc account) string {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/entitlements", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusOK)
	var body struct {
		Products json.RawMessage `json:"products"`
	}
	r.decode(e.t, &body)
	var compact bytes.Buffer
	if err := json.Compact(&compact, body.Products); err != nil {
		e.t.Fatalf("products %s: %v", body.Products, err)
	}
	return compact.String()
}

// compactBody returns the response body as compact JSON.
func compactBody(t *testing.T, r *response) string {
	t.Helper()
	var compact bytes.Buffer
	if err := json.Compact(&compact, r.Body); err != nil {
		t.Fatalf("compact body %s: %v", r, err)
	}
	return compact.String()
}

// panicMessage runs fn and returns the panic value as text.
func panicMessage(fn func()) (msg string, panicked bool) {
	defer func() {
		if v := recover(); v != nil {
			msg, panicked = fmt.Sprint(v), true
		}
	}()
	fn()
	return "", false
}
