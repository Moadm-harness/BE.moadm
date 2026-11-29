package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/config"
	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/dbtest"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const (
	e2eJWTSecret     = "e2e-jwt-secret-e2e-jwt-secret-000"
	e2eWebhookSecret = "e2e-webhook-secret"
	e2eFrontendURL   = "http://localhost:3000"
	e2eMonthlyPrice  = "pri_month"
	e2eYearlyPrice   = "pri_year"
)

var (
	e2eBase      = time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	e2ePeriodEnd = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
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

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type sentMail struct {
	to   string
	link string
}

type fakeMailer struct {
	mu   sync.Mutex
	fail bool
	sent []sentMail
}

func (m *fakeMailer) SendMagicLink(_ context.Context, to, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to, link})
	if m.fail {
		return errors.New("smtp unavailable")
	}
	return nil
}

func (m *fakeMailer) setFail(fail bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = fail
}

func (m *fakeMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func (m *fakeMailer) lastLink(t *testing.T) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		t.Fatal("no mail was sent")
	}
	return m.sent[len(m.sent)-1].link
}

func (m *fakeMailer) lastToken(t *testing.T) string {
	t.Helper()
	link := m.lastLink(t)
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("mail link %q has no token (%v)", link, err)
	}
	return u.Query().Get("token")
}

func isStatusOK(body []byte) bool {
	var v map[string]any
	return json.Unmarshal(body, &v) == nil && len(v) == 1 && v["status"] == "ok"
}

type paddleState struct {
	status    string
	priceID   string
	scheduled string
}

type paddleCall struct {
	Method string
	Path   string
	Body   map[string]json.RawMessage
}

// fakePaddle stands in for the Paddle API. IDs that start with sub_fail always get a 500.
type fakePaddle struct {
	srv   *httptest.Server
	mu    sync.Mutex
	subs  map[string]*paddleState
	calls []paddleCall
	tick  int
}

func newFakePaddle(t *testing.T) *fakePaddle {
	t.Helper()
	f := &fakePaddle{subs: map[string]*paddleState{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePaddle) put(id string, st paddleState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[id] = &st
}

func (f *fakePaddle) Calls() []paddleCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]paddleCall(nil), f.calls...)
}

func (f *fakePaddle) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &body)

	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, paddleCall{r.Method, r.URL.Path, body})

	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/subscriptions/"), "/")
	id := parts[0]
	st := f.subs[id]
	if strings.HasPrefix(id, "sub_fail") || st == nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"type":"api_error","code":"internal_error","detail":"fake failure"},"meta":{"request_id":"req_fake"}}`)
		return
	}
	switch {
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "cancel":
		st.scheduled = "cancel"
	case r.Method == http.MethodPatch:
		if v, ok := body["scheduled_change"]; ok && string(v) == "null" {
			st.scheduled = ""
		}
		var items []struct {
			PriceID string `json:"price_id"`
		}
		if json.Unmarshal(body["items"], &items) == nil && len(items) > 0 {
			st.priceID = items[0].PriceID
		}
	}
	f.tick++
	out, _ := json.Marshal(map[string]any{
		"data": paddleJSON(id, *st, e2eBase.Add(time.Duration(f.tick)*time.Hour)),
		"meta": map[string]any{"request_id": "req_fake"},
	})
	_, _ = w.Write(out)
}

func paddleJSON(id string, st paddleState, updatedAt time.Time) map[string]any {
	var change any
	if st.scheduled != "" {
		change = map[string]any{"action": st.scheduled, "effective_at": e2ePeriodEnd.Format(time.RFC3339), "resume_at": nil}
	}
	return map[string]any{
		"id":                     id,
		"status":                 st.status,
		"customer_id":            "ctm_" + id,
		"created_at":             e2eBase.Format(time.RFC3339),
		"updated_at":             updatedAt.Format(time.RFC3339),
		"current_billing_period": map[string]any{"starts_at": e2eBase.Format(time.RFC3339), "ends_at": e2ePeriodEnd.Format(time.RFC3339)},
		"scheduled_change":       change,
		"items":                  []any{map[string]any{"status": "active", "quantity": 1, "price": map[string]any{"id": st.priceID}}},
		"custom_data":            nil,
	}
}

type e2eEnv struct {
	deps   deps
	db     *db.DB
	clock  *testClock
	mailer *fakeMailer
	paddle *fakePaddle
	srv    *httptest.Server
	client *http.Client
}

// newTestDeps builds the deps that newHandler gets in production, with fakes at the outer edges.
func newTestDeps(t *testing.T, frontendURL string) *e2eEnv {
	t.Helper()
	e := &e2eEnv{
		db:     dbtest.Open(t),
		clock:  &testClock{now: time.Now().UTC().Truncate(time.Second)},
		mailer: &fakeMailer{},
		paddle: newFakePaddle(t),
	}
	vars := map[string]string{
		"DATABASE_PATH":           filepath.Join(t.TempDir(), "unused.db"),
		"JWT_SECRET":              e2eJWTSecret,
		"FRONTEND_URL":            frontendURL,
		"MAILER":                  "log",
		"PADDLE_API_KEY":          "test-key",
		"PADDLE_API_BASE_URL":     e.paddle.srv.URL,
		"PADDLE_WEBHOOK_SECRET":   e2eWebhookSecret,
		"PADDLE_PRICE_ID_MONTHLY": e2eMonthlyPrice,
		"PADDLE_PRICE_ID_YEARLY":  e2eYearlyPrice,
	}
	cfg, err := config.Load(func(key string) string { return vars[key] })
	if err != nil || cfg == nil {
		t.Fatalf("config.Load = %v, %v, want a config", cfg, err)
	}
	gateway, err := paddle.NewGateway(cfg.PaddleAPIKey, cfg.PaddleAPIBaseURL)
	if err != nil {
		t.Fatalf("paddle.NewGateway: %v", err)
	}
	e.deps = deps{Config: cfg, DB: e.db, Now: e.clock.Now, Mailer: e.mailer, Gateway: gateway}
	return e
}

func newE2E(t *testing.T) *e2eEnv {
	t.Helper()
	e := newTestDeps(t, e2eFrontendURL)
	e.srv = httptest.NewServer(newHandler(e.deps))
	t.Cleanup(e.srv.Close)
	e.client = &http.Client{Timeout: 10 * time.Second}
	return e
}

type result struct {
	status int
	header http.Header
	body   []byte
}

// request sends one HTTP request. headers are key, value pairs.
func (e *e2eEnv) request(t *testing.T, method, path, token, body string, headers ...string) result {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return result{resp.StatusCode, resp.Header, data}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func expectCode(t *testing.T, r result, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Errorf("status = %d, want %d (body %s)", r.status, status, r.body)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Errorf("error body %q is not JSON: %v", r.body, err)
	}
	if body.Error.Code != code {
		t.Errorf("error.code = %q, want %q", body.Error.Code, code)
	}
}

type session struct {
	magicToken   string
	accessToken  string
	refreshToken string
	expiresIn    int
	userID       string
	email        string
}

func (e *e2eEnv) login(t *testing.T, email string) session {
	t.Helper()
	r := e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", jsonOf(map[string]string{"email": email}))
	if r.status != http.StatusAccepted {
		t.Fatalf("magic-link status = %d, want 202 (body %s)", r.status, r.body)
	}
	token := e.mailer.lastToken(t)
	v := e.request(t, http.MethodPost, "/api/v1/auth/magic-link/verify", "", jsonOf(map[string]string{"token": token}))
	if v.status != http.StatusOK {
		t.Fatalf("verify status = %d, want 200 (body %s)", v.status, v.body)
	}
	var out struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresIn    int    `json:"expiresIn"`
		User         struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(v.body, &out); err != nil {
		t.Fatalf("verify body %q: %v", v.body, err)
	}
	return session{token, out.AccessToken, out.RefreshToken, out.ExpiresIn, out.User.ID, out.User.Email}
}

func signWebhook(body []byte) string {
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(e2eWebhookSecret))
	_, _ = fmt.Fprintf(mac, "%d:", ts)
	mac.Write(body)
	return fmt.Sprintf("ts=%d;h1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func (e *e2eEnv) webhook(t *testing.T, body []byte) result {
	t.Helper()
	return e.request(t, http.MethodPost, "/api/v1/webhooks/paddle", "", string(body), "Paddle-Signature", signWebhook(body))
}

func webhookEvent(eventID, eventType string, occurredAt time.Time, data any) []byte {
	b, _ := json.Marshal(map[string]any{
		"event_id":        eventID,
		"event_type":      eventType,
		"occurred_at":     occurredAt.Format(time.RFC3339Nano),
		"notification_id": "ntf_" + eventID,
		"data":            data,
	})
	return b
}

func ownedData(subID, userID string, st paddleState) map[string]any {
	d := paddleJSON(subID, st, e2eBase)
	d["custom_data"] = map[string]any{"user_id": userID}
	return d
}

// seed registers the subscription in the fake Paddle and stores it with a signed subscription.created webhook.
func (e *e2eEnv) seed(t *testing.T, userID, subID string, st paddleState) {
	t.Helper()
	e.paddle.put(subID, st)
	r := e.webhook(t, webhookEvent("evt_seed_"+subID, "subscription.created", e2eBase, ownedData(subID, userID, st)))
	if r.status != http.StatusOK {
		t.Fatalf("seed webhook status = %d, want 200 (body %s)", r.status, r.body)
	}
}

type subscriptionBody struct {
	Status           string          `json:"status"`
	Interval         string          `json:"interval"`
	CurrentPeriodEnd *string         `json:"currentPeriodEnd"`
	ScheduledChange  json.RawMessage `json:"scheduledChange"`
}

func decodeSubscription(t *testing.T, r result) *subscriptionBody {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", r.body, err)
	}
	raw, ok := body["subscription"]
	if !ok {
		t.Fatalf("body %s has no subscription field", r.body)
	}
	if string(raw) == "null" {
		return nil
	}
	var s subscriptionBody
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("subscription %s: %v", raw, err)
	}
	return &s
}

func (e *e2eEnv) subscription(t *testing.T, s session) *subscriptionBody {
	t.Helper()
	r := e.request(t, http.MethodGet, "/api/v1/subscription", s.accessToken, "")
	if r.status != http.StatusOK {
		t.Fatalf("GET subscription status = %d, want 200 (body %s)", r.status, r.body)
	}
	return decodeSubscription(t, r)
}

func (e *e2eEnv) products(t *testing.T, s session) string {
	t.Helper()
	r := e.request(t, http.MethodGet, "/api/v1/entitlements", s.accessToken, "")
	if r.status != http.StatusOK {
		t.Fatalf("GET entitlements status = %d, want 200 (body %s)", r.status, r.body)
	}
	var body struct {
		Products json.RawMessage `json:"products"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("entitlements body %q: %v", r.body, err)
	}
	return strings.ReplaceAll(string(body.Products), " ", "")
}

func (e *e2eEnv) scalar(t *testing.T, query string, args ...any) string {
	t.Helper()
	var v string
	if err := e.db.QueryRowContext(context.Background(), query, args...).Scan(&v); err != nil {
		t.Errorf("%s: %v", query, err)
	}
	return v
}

func (e *e2eEnv) snapshot(t *testing.T) string {
	t.Helper()
	rows, err := e.db.QueryContext(context.Background(), `SELECT * FROM subscriptions ORDER BY 1`)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	var sb strings.Builder
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("snapshot scan: %v", err)
		}
		fmt.Fprintf(&sb, "%v\n", values)
	}
	return sb.String()
}

func corsHeaderNames(h http.Header) []string {
	var names []string
	for key := range h {
		if strings.HasPrefix(strings.ToLower(key), "access-control-") {
			names = append(names, key)
		}
	}
	return names
}

var (
	activeMonthly   = paddleState{status: "active", priceID: e2eMonthlyPrice}
	cancelScheduled = paddleState{status: "active", priceID: e2eMonthlyPrice, scheduled: "cancel"}
	pastDueMonthly  = paddleState{status: "past_due", priceID: e2eMonthlyPrice}
	trialingMonthly = paddleState{status: "trialing", priceID: e2eMonthlyPrice}
	canceledMonthly = paddleState{status: "canceled", priceID: e2eMonthlyPrice}
	pausedMonthly   = paddleState{status: "paused", priceID: e2eMonthlyPrice}
)

func TestE2E_AC01_RequestMagicLink(t *testing.T) {
	e := newE2E(t)
	r := e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"user@example.com"}`)

	if r.status != http.StatusAccepted || len(r.body) != 0 {
		t.Fatalf("response = %d %q, want 202 with empty body", r.status, r.body)
	}
	if n := e.mailer.count(); n != 1 {
		t.Fatalf("mails = %d, want 1", n)
	}
	token := e.mailer.lastToken(t)
	if link := e.mailer.lastLink(t); !strings.HasPrefix(link, e2eFrontendURL+"/auth/verify?token=") {
		t.Errorf("link = %q, want prefix %s/auth/verify?token=", link, e2eFrontendURL)
	}
	if hash := e.scalar(t, `SELECT token_hash FROM magic_link_tokens WHERE email = ?`, "user@example.com"); hash == "" || hash == token {
		t.Errorf("token_hash = %q, want a hash that is not the raw token", hash)
	}
}

func TestE2E_AC02_VerifyNewEmail(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "new@example.com")

	if s.accessToken == "" || s.refreshToken == "" || s.expiresIn != 900 || s.userID == "" || s.email != "new@example.com" {
		t.Errorf("session = %+v, want tokens, expiresIn 900, and the new user", s)
	}
	if n := e.scalar(t, `SELECT COUNT(*) FROM users`); n != "1" {
		t.Errorf("users = %s, want 1", n)
	}
}

func TestE2E_AC03_VerifyExistingEmail(t *testing.T) {
	e := newE2E(t)
	first := e.login(t, "same@example.com")
	e.clock.Advance(61 * time.Second)
	second := e.login(t, "same@example.com")

	if first.userID == "" || second.userID != first.userID {
		t.Errorf("user ids = %q then %q, want the same id", first.userID, second.userID)
	}
	if n := e.scalar(t, `SELECT COUNT(*) FROM users`); n != "1" {
		t.Errorf("users = %s, want 1", n)
	}
}

func TestE2E_AC04_Refresh(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")

	r := e.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonOf(map[string]string{"refreshToken": s.refreshToken}))
	if r.status != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200 (body %s)", r.status, r.body)
	}
	var out struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	_ = json.Unmarshal(r.body, &out)
	if out.AccessToken == "" || out.RefreshToken == "" || out.RefreshToken == s.refreshToken {
		t.Errorf("tokens = %+v, want a new pair", out)
	}
	old := e.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonOf(map[string]string{"refreshToken": s.refreshToken}))
	if old.status != http.StatusUnauthorized {
		t.Errorf("old refresh token = %d, want 401", old.status)
	}
}

func TestE2E_AC05_Logout(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")

	r := e.request(t, http.MethodPost, "/api/v1/auth/logout", "", jsonOf(map[string]string{"refreshToken": s.refreshToken}))
	if r.status != http.StatusNoContent || len(r.body) != 0 {
		t.Errorf("logout = %d %q, want 204 with empty body", r.status, r.body)
	}
	next := e.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonOf(map[string]string{"refreshToken": s.refreshToken}))
	if next.status != http.StatusUnauthorized {
		t.Errorf("refresh after logout = %d, want 401", next.status)
	}
}

func TestE2E_AC06_Plans(t *testing.T) {
	e := newE2E(t)
	r := e.request(t, http.MethodGet, "/api/v1/plans", "", "")
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.status)
	}
	var body struct {
		Plans []struct {
			Code     string   `json:"code"`
			Products []string `json:"products"`
			Prices   []struct {
				Interval      string `json:"interval"`
				PaddlePriceID string `json:"paddlePriceId"`
			} `json:"prices"`
		} `json:"plans"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil || len(body.Plans) != 1 {
		t.Fatalf("plans body %s (%v), want one plan", r.body, err)
	}
	plan := body.Plans[0]
	prices := map[string]string{}
	for _, p := range plan.Prices {
		prices[p.Interval] = p.PaddlePriceID
	}
	if plan.Code != "pro" || len(plan.Products) != 1 || plan.Products[0] != "ai-kit" ||
		prices["month"] != e2eMonthlyPrice || prices["year"] != e2eYearlyPrice || len(prices) != 2 {
		t.Errorf("plan = %+v, want pro, [ai-kit], month and year prices", plan)
	}
}

func TestE2E_AC07_CreatedWebhook(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	sub := e.subscription(t, s)
	if sub == nil || sub.Status != "active" || sub.Interval != "month" ||
		sub.CurrentPeriodEnd == nil || *sub.CurrentPeriodEnd != "2026-12-29T00:00:00Z" {
		t.Errorf("subscription = %+v, want active, month, 2026-12-29T00:00:00Z", sub)
	}
}

func TestE2E_AC08_NoSubscription(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	if sub := e.subscription(t, s); sub != nil {
		t.Errorf("subscription = %+v, want null", sub)
	}
}

func TestE2E_AC09_Cancel(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	r := e.request(t, http.MethodPost, "/api/v1/subscription/cancellation", s.accessToken, "")
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", r.status, r.body)
	}
	calls := e.paddle.Calls()
	if len(calls) != 1 || calls[0].Method != http.MethodPost || calls[0].Path != "/subscriptions/sub_1/cancel" ||
		string(calls[0].Body["effective_from"]) != `"next_billing_period"` {
		t.Errorf("Paddle calls = %+v, want one cancel with effective_from next_billing_period", calls)
	}
	sub := decodeSubscription(t, r)
	if sub == nil || sub.Status != "active" {
		t.Fatalf("subscription = %+v, want active", sub)
	}
	var change struct {
		Action      string `json:"action"`
		EffectiveAt string `json:"effectiveAt"`
	}
	if err := json.Unmarshal(sub.ScheduledChange, &change); err != nil || change.Action != "cancel" || change.EffectiveAt != "2026-12-29T00:00:00Z" {
		t.Errorf("scheduledChange = %s, want cancel at 2026-12-29T00:00:00Z", sub.ScheduledChange)
	}
}

func TestE2E_AC10_RemoveCancellation(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", cancelScheduled)

	r := e.request(t, http.MethodDelete, "/api/v1/subscription/cancellation", s.accessToken, "")
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", r.status, r.body)
	}
	calls := e.paddle.Calls()
	if len(calls) != 1 || calls[0].Method != http.MethodPatch || string(calls[0].Body["scheduled_change"]) != "null" {
		t.Errorf("Paddle calls = %+v, want one PATCH with scheduled_change null", calls)
	}
	if sub := decodeSubscription(t, r); sub == nil || string(sub.ScheduledChange) != "null" {
		t.Errorf("subscription = %+v, want scheduledChange null", sub)
	}
}

func TestE2E_AC11_ChangeToYear(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	r := e.request(t, http.MethodPatch, "/api/v1/subscription", s.accessToken, `{"interval":"year"}`)
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", r.status, r.body)
	}
	calls := e.paddle.Calls()
	if len(calls) != 1 || calls[0].Method != http.MethodPatch ||
		!strings.Contains(string(calls[0].Body["items"]), `"price_id":"`+e2eYearlyPrice+`"`) ||
		string(calls[0].Body["proration_billing_mode"]) != `"prorated_next_billing_period"` {
		t.Errorf("Paddle calls = %+v, want one PATCH with the yearly price and prorated_next_billing_period", calls)
	}
	if sub := decodeSubscription(t, r); sub == nil || sub.Interval != "year" {
		t.Errorf("subscription = %+v, want interval year", sub)
	}
}

func TestE2E_AC12_CanceledWebhook(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	data := ownedData("sub_1", s.userID, canceledMonthly)
	data["current_billing_period"] = nil
	if r := e.webhook(t, webhookEvent("evt_2", "subscription.canceled", e2eBase.Add(time.Hour), data)); r.status != http.StatusOK {
		t.Fatalf("canceled webhook = %d, want 200", r.status)
	}
	if sub := e.subscription(t, s); sub == nil || sub.Status != "canceled" {
		t.Errorf("subscription = %+v, want canceled", sub)
	}
	if got := e.products(t, s); got != "[]" {
		t.Errorf("products = %s, want []", got)
	}
}

func TestE2E_AC13_ActiveEntitlements(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)
	if got := e.products(t, s); got != `["ai-kit"]` {
		t.Errorf("products = %s, want [\"ai-kit\"]", got)
	}
}

func TestE2E_AC14_PastDueOrTrialingEntitlements(t *testing.T) {
	for name, st := range map[string]paddleState{"past_due": pastDueMonthly, "trialing": trialingMonthly} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t)
			s := e.login(t, "user@example.com")
			e.seed(t, s.userID, "sub_1", st)
			if got := e.products(t, s); got != `["ai-kit"]` {
				t.Errorf("products = %s, want [\"ai-kit\"]", got)
			}
		})
	}
}

func TestE2E_AC15_HealthzOnEmptyDatabase(t *testing.T) {
	e := newE2E(t)
	r := e.request(t, http.MethodGet, "/healthz", "", "")
	if r.status != http.StatusOK || !isStatusOK(r.body) {
		t.Errorf("healthz = %d %s, want 200 {\"status\":\"ok\"}", r.status, r.body)
	}
	if n := e.scalar(t, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'subscriptions'`); n != "1" {
		t.Errorf("subscriptions table count = %s, want 1 after migration", n)
	}
}

func TestE2E_AC16_CORSPreflight(t *testing.T) {
	e := newE2E(t)
	r := e.request(t, http.MethodOptions, "/api/v1/subscription", "", "",
		"Origin", e2eFrontendURL, "Access-Control-Request-Method", http.MethodPatch)
	if r.status != http.StatusNoContent ||
		r.header.Get("Access-Control-Allow-Origin") != e2eFrontendURL ||
		r.header.Get("Access-Control-Allow-Methods") != "GET, POST, PATCH, DELETE" ||
		r.header.Get("Access-Control-Allow-Headers") != "Authorization, Content-Type" {
		t.Errorf("preflight = %d %v, want 204 with the CORS headers", r.status, r.header)
	}
	actual := e.request(t, http.MethodGet, "/api/v1/plans", "", "", "Origin", e2eFrontendURL)
	if actual.header.Get("Access-Control-Allow-Origin") != e2eFrontendURL {
		t.Errorf("actual request Access-Control-Allow-Origin = %q, want %q", actual.header.Get("Access-Control-Allow-Origin"), e2eFrontendURL)
	}
}

func TestE2E_EC01_InvalidEmail(t *testing.T) {
	e := newE2E(t)
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"not-an-email"}`), http.StatusBadRequest, "INVALID_EMAIL")
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{}`), http.StatusBadRequest, "INVALID_EMAIL")
	if n := e.mailer.count(); n != 0 {
		t.Errorf("mails = %d, want 0", n)
	}
}

func TestE2E_EC02_RepeatWithin60Seconds(t *testing.T) {
	e := newE2E(t)
	if r := e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"user@example.com"}`); r.status != http.StatusAccepted {
		t.Fatalf("first request = %d, want 202", r.status)
	}
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"user@example.com"}`), http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
	if n := e.mailer.count(); n != 1 {
		t.Errorf("mails = %d, want 1", n)
	}
}

func TestE2E_EC03_InvalidMagicLink(t *testing.T) {
	e := newE2E(t)
	used := e.login(t, "used@example.com").magicToken
	verify := func(token string) result {
		return e.request(t, http.MethodPost, "/api/v1/auth/magic-link/verify", "", jsonOf(map[string]string{"token": token}))
	}
	expectCode(t, verify(used), http.StatusUnauthorized, "INVALID_MAGIC_LINK")
	expectCode(t, verify("unknown-token"), http.StatusUnauthorized, "INVALID_MAGIC_LINK")

	if r := e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"late@example.com"}`); r.status != http.StatusAccepted {
		t.Fatalf("magic-link = %d, want 202", r.status)
	}
	expired := e.mailer.lastToken(t)
	e.clock.Advance(16 * time.Minute)
	r := verify(expired)
	expectCode(t, r, http.StatusUnauthorized, "INVALID_MAGIC_LINK")
	if strings.Contains(string(r.body), "accessToken") {
		t.Error("response contains accessToken, want no tokens")
	}
}

func TestE2E_EC04_Unauthorized(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	expectCode(t, e.request(t, http.MethodGet, "/api/v1/subscription", "", ""), http.StatusUnauthorized, "UNAUTHORIZED")
	expectCode(t, e.request(t, http.MethodGet, "/api/v1/subscription", "garbage", ""), http.StatusUnauthorized, "UNAUTHORIZED")
	e.clock.Advance(16 * time.Minute)
	expectCode(t, e.request(t, http.MethodGet, "/api/v1/entitlements", s.accessToken, ""), http.StatusUnauthorized, "UNAUTHORIZED")
}

func TestE2E_EC05_InvalidRefreshToken(t *testing.T) {
	e := newE2E(t)
	refresh := func(token string) result {
		return e.request(t, http.MethodPost, "/api/v1/auth/refresh", "", jsonOf(map[string]string{"refreshToken": token}))
	}
	rotated := e.login(t, "rotated@example.com").refreshToken
	if r := refresh(rotated); r.status != http.StatusOK {
		t.Fatalf("first refresh = %d, want 200", r.status)
	}
	expectCode(t, refresh(rotated), http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")
	expectCode(t, refresh("unknown"), http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")

	expired := e.login(t, "expired@example.com").refreshToken
	e.clock.Advance(31 * 24 * time.Hour)
	expectCode(t, refresh(expired), http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")
}

func TestE2E_EC06_InvalidSignature(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	body := webhookEvent("evt_1", "subscription.created", e2eBase, ownedData("sub_1", s.userID, activeMonthly))

	r := e.request(t, http.MethodPost, "/api/v1/webhooks/paddle", "", string(body))
	expectCode(t, r, http.StatusUnauthorized, "INVALID_SIGNATURE")
	if n := e.scalar(t, `SELECT COUNT(*) FROM webhook_events`); n != "0" {
		t.Errorf("webhook_events = %s, want 0", n)
	}
}

func TestE2E_EC07_DuplicateEvent(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	again := webhookEvent("evt_seed_sub_1", "subscription.updated", e2eBase.Add(time.Hour), ownedData("sub_1", s.userID, pastDueMonthly))
	if r := e.webhook(t, again); r.status != http.StatusOK {
		t.Errorf("duplicate webhook = %d, want 200", r.status)
	}
	if sub := e.subscription(t, s); sub == nil || sub.Status != "active" {
		t.Errorf("subscription = %+v, want active kept", sub)
	}
}

func TestE2E_EC08_OlderEvent(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)

	older := webhookEvent("evt_old", "subscription.updated", e2eBase.Add(-time.Hour), ownedData("sub_1", s.userID, pastDueMonthly))
	if r := e.webhook(t, older); r.status != http.StatusOK {
		t.Errorf("older webhook = %d, want 200", r.status)
	}
	if sub := e.subscription(t, s); sub == nil || sub.Status != "active" {
		t.Errorf("subscription = %+v, want active kept", sub)
	}
}

func TestE2E_EC09_UnmatchedOwner(t *testing.T) {
	e := newE2E(t)
	data := paddleJSON("sub_1", activeMonthly, e2eBase)
	if r := e.webhook(t, webhookEvent("evt_1", "subscription.created", e2eBase, data)); r.status != http.StatusOK {
		t.Errorf("webhook = %d, want 200", r.status)
	}
	if got := e.scalar(t, `SELECT result FROM webhook_events WHERE event_id = ?`, "evt_1"); got != "unmatched" {
		t.Errorf("result = %q, want unmatched", got)
	}
	if n := e.scalar(t, `SELECT COUNT(*) FROM subscriptions`); n != "0" {
		t.Errorf("subscriptions = %s, want 0", n)
	}
}

func TestE2E_EC10_IgnoredEventType(t *testing.T) {
	e := newE2E(t)
	body := webhookEvent("evt_1", "transaction.completed", e2eBase, map[string]any{"id": "txn_1", "status": "completed"})
	if r := e.webhook(t, body); r.status != http.StatusOK {
		t.Errorf("webhook = %d, want 200", r.status)
	}
	if got := e.scalar(t, `SELECT result FROM webhook_events WHERE event_id = ?`, "evt_1"); got != "ignored" {
		t.Errorf("result = %q, want ignored", got)
	}
}

func TestE2E_EC11_NoValidSubscription(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/subscription/cancellation", s.accessToken, ""), http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND")
	expectCode(t, e.request(t, http.MethodDelete, "/api/v1/subscription/cancellation", s.accessToken, ""), http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND")
	expectCode(t, e.request(t, http.MethodPatch, "/api/v1/subscription", s.accessToken, `{"interval":"year"}`), http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND")
	if calls := e.paddle.Calls(); len(calls) != 0 {
		t.Errorf("Paddle calls = %d, want 0", len(calls))
	}
}

func TestE2E_EC12_CancellationAlreadyScheduled(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", cancelScheduled)
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/subscription/cancellation", s.accessToken, ""), http.StatusConflict, "CANCELLATION_ALREADY_SCHEDULED")
	if calls := e.paddle.Calls(); len(calls) != 0 {
		t.Errorf("Paddle calls = %d, want 0", len(calls))
	}
}

func TestE2E_EC13_NoScheduledCancellation(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)
	expectCode(t, e.request(t, http.MethodDelete, "/api/v1/subscription/cancellation", s.accessToken, ""), http.StatusConflict, "NO_SCHEDULED_CANCELLATION")
}

func TestE2E_EC14_SameOrInvalidInterval(t *testing.T) {
	e := newE2E(t)
	s := e.login(t, "user@example.com")
	e.seed(t, s.userID, "sub_1", activeMonthly)
	expectCode(t, e.request(t, http.MethodPatch, "/api/v1/subscription", s.accessToken, `{"interval":"month"}`), http.StatusConflict, "SAME_INTERVAL")
	expectCode(t, e.request(t, http.MethodPatch, "/api/v1/subscription", s.accessToken, `{"interval":"week"}`), http.StatusBadRequest, "INVALID_INTERVAL")
}

func TestE2E_EC15_NotChangeable(t *testing.T) {
	for name, st := range map[string]paddleState{"cancel scheduled": cancelScheduled, "past_due": pastDueMonthly} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t)
			s := e.login(t, "user@example.com")
			e.seed(t, s.userID, "sub_1", st)
			expectCode(t, e.request(t, http.MethodPatch, "/api/v1/subscription", s.accessToken, `{"interval":"year"}`), http.StatusConflict, "SUBSCRIPTION_NOT_CHANGEABLE")
			if calls := e.paddle.Calls(); len(calls) != 0 {
				t.Errorf("Paddle calls = %d, want 0", len(calls))
			}
		})
	}
}

func TestE2E_EC16_PaymentProviderError(t *testing.T) {
	cases := []struct {
		name   string
		state  paddleState
		method string
		path   string
		body   string
	}{
		{"cancel", activeMonthly, http.MethodPost, "/api/v1/subscription/cancellation", ""},
		{"remove cancellation", cancelScheduled, http.MethodDelete, "/api/v1/subscription/cancellation", ""},
		{"change interval", activeMonthly, http.MethodPatch, "/api/v1/subscription", `{"interval":"year"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2E(t)
			s := e.login(t, "user@example.com")
			e.seed(t, s.userID, "sub_fail_1", tc.state)
			before := e.snapshot(t)

			expectCode(t, e.request(t, tc.method, tc.path, s.accessToken, tc.body), http.StatusBadGateway, "PAYMENT_PROVIDER_ERROR")
			if after := e.snapshot(t); after != before {
				t.Errorf("subscriptions changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

func TestE2E_EC17_NoValidSubscriptionEntitlements(t *testing.T) {
	t.Run("no history", func(t *testing.T) {
		e := newE2E(t)
		if got := e.products(t, e.login(t, "user@example.com")); got != "[]" {
			t.Errorf("products = %s, want []", got)
		}
	})
	for name, st := range map[string]paddleState{"canceled": canceledMonthly, "paused": pausedMonthly} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t)
			s := e.login(t, "user@example.com")
			e.seed(t, s.userID, "sub_1", st)
			if got := e.products(t, s); got != "[]" {
				t.Errorf("products = %s, want []", got)
			}
		})
	}
}

func TestE2E_EC19_MailSendFailure(t *testing.T) {
	e := newE2E(t)
	e.mailer.setFail(true)
	expectCode(t, e.request(t, http.MethodPost, "/api/v1/auth/magic-link", "", `{"email":"user@example.com"}`), http.StatusBadGateway, "MAIL_SEND_FAILED")

	token := e.mailer.lastToken(t)
	r := e.request(t, http.MethodPost, "/api/v1/auth/magic-link/verify", "", jsonOf(map[string]string{"token": token}))
	expectCode(t, r, http.StatusUnauthorized, "INVALID_MAGIC_LINK")
}

func TestE2E_EC20_InvalidPayload(t *testing.T) {
	e := newE2E(t)
	body := []byte("not json")
	r := e.request(t, http.MethodPost, "/api/v1/webhooks/paddle", "", string(body), "Paddle-Signature", signWebhook(body))
	expectCode(t, r, http.StatusBadRequest, "INVALID_PAYLOAD")
}

func TestE2E_EC21_CORSOtherOrigin(t *testing.T) {
	e := newE2E(t)
	for name, headers := range map[string][]string{
		"other origin": {"Origin", "https://evil.example"},
		"no Origin":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			r := e.request(t, http.MethodGet, "/api/v1/plans", "", "", headers...)
			if r.status != http.StatusOK {
				t.Errorf("status = %d, want 200", r.status)
			}
			if names := corsHeaderNames(r.header); len(names) != 0 {
				t.Errorf("CORS headers = %v, want none", names)
			}
		})
	}
}
