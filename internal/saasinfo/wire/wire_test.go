package wire_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey/catalog"
	"github.com/Moadm-harness/BE.moadm/internal/platform/mail"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/wire"
)

const (
	paddleKey      = "pdl_test_key"
	allowedPrice   = "pri_allowed"
	password       = "password-1234"
	initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	toolsListBody  = `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
)

type stack struct {
	t      *testing.T
	url    string
	db     *sql.DB
	fake   *paddletest.Fake
	subs   *auth.SQLiteSubscriptionStore
	mailer *captureMailer
	emails int
}

// captureMailer keeps the newest mail body per recipient so a test can open the verification link.
type captureMailer struct {
	mu     sync.Mutex
	bodies map[string]string
}

func (m *captureMailer) Send(_ context.Context, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bodies == nil {
		m.bodies = map[string]string{}
	}
	m.bodies[msg.To] = msg.Body
	return nil
}

func (m *captureMailer) tokenFor(to string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, rest, _ := strings.Cut(m.bodies[to], "?token=")
	token, _, _ := strings.Cut(rest, "\n")
	return token
}

func newStack(t *testing.T) *stack {
	t.Helper()
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)
	fake, paddleSrv := paddletest.NewServer(paddleKey)
	t.Cleanup(paddleSrv.Close)

	db, err := app.OpenDatabase(ctx, filepath.Join(t.TempDir(), "moadm.db"), app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	mcpHandler, err := wire.NewMCPHandler(ctx, db, wire.Config{
		PaddleAPIKey:    paddleKey,
		PaddleBaseURL:   paddleSrv.URL,
		AllowedPriceIDs: []string{allowedPrice},
		Providers:       []saasinfo.Provider{{ID: "aws", Name: "AWS", Category: saasinfo.CategoryIaaS}},
		Logger:          logger,
		HTTPClient:      paddleSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMCPHandler: %v", err)
	}
	survey, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	cfg := app.Config{
		Port:                8080,
		JWTSecret:           strings.Repeat("j", 40),
		KeyEncryptionSecret: strings.Repeat("k", 40),
		PublicBaseURL:       "http://kit.test",
		FEBaseURL:           "http://fe.test",
		StorageDir:          t.TempDir(),
	}
	mailer := &captureMailer{}
	h := app.NewHandler(cfg, db, app.Options{Survey: survey, BcryptCost: bcrypt.MinCost, Logger: logger, MCP: mcpHandler, Mailer: mailer})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &stack{t: t, url: ts.URL, db: db, fake: fake, subs: auth.NewSQLiteSubscriptionStore(db), mailer: mailer}
}

type result struct {
	StatusCode int
	body       []byte
}

func (s *stack) call(method, path, token string, body io.Reader) *result {
	s.t.Helper()
	req, err := http.NewRequest(method, s.url+path, body)
	if err != nil {
		s.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatalf("read %s %s: %v", method, path, err)
	}
	return &result{StatusCode: resp.StatusCode, body: data}
}

func decode(t *testing.T, r *result, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
}

// newAccountKey signs up, logs in and issues an account key, as the README flow does.
func (s *stack) newAccountKey() (accountID, key string) {
	s.t.Helper()
	s.emails++
	email := fmt.Sprintf("user%d@example.com", s.emails)
	creds := map[string]string{"email": email, "password": password}
	body, _ := json.Marshal(creds)
	signup := s.call(http.MethodPost, "/v1/auth/signup", "", bytes.NewReader(body))
	var created struct {
		AccountID string `json:"accountId"`
	}
	decode(s.t, signup, &created)
	verifyBody, _ := json.Marshal(map[string]string{"token": s.mailer.tokenFor(email)})
	if v := s.call(http.MethodPost, "/v1/auth/verify-email", "", bytes.NewReader(verifyBody)); v.StatusCode != http.StatusOK {
		s.t.Fatalf("verify-email status = %d, body = %s", v.StatusCode, v.body)
	}
	login := s.call(http.MethodPost, "/v1/auth/login", "", bytes.NewReader(body))
	var tok struct {
		AccessToken string `json:"accessToken"`
	}
	decode(s.t, login, &tok)
	issued := s.call(http.MethodPost, "/v1/account/key", tok.AccessToken, nil)
	var k struct {
		AccountKey string `json:"accountKey"`
	}
	decode(s.t, issued, &k)
	if created.AccountID == "" || k.AccountKey == "" {
		s.t.Fatalf("signup/key flow returned empty account %q or key", created.AccountID)
	}
	return created.AccountID, k.AccountKey
}

func (s *stack) linkedKey(sub, status string) string {
	s.t.Helper()
	id, key := s.newAccountKey()
	if err := s.subs.Link(context.Background(), id, sub, time.Now()); err != nil {
		s.t.Fatalf("Link: %v", err)
	}
	if status != "" {
		s.fake.SetSubscription(sub, status, allowedPrice)
	}
	return key
}

func errorCode(t *testing.T, resp *result) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	decode(t, resp, &body)
	return body.Code
}

func TestHTTP_AC01_InitializeAndListTools(t *testing.T) {
	s := newStack(t)
	key := s.linkedKey("sub_active", "active")

	resp := s.call(http.MethodPost, "/mcp", key, strings.NewReader(initializeBody))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d body %q, want 200", resp.StatusCode, resp.body)
	}
	var init struct {
		Result struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	decode(t, resp, &init)
	if init.Result.ServerInfo.Name != "saas-info" {
		t.Errorf("serverInfo.name = %q, want saas-info", init.Result.ServerInfo.Name)
	}

	list := s.call(http.MethodPost, "/mcp", key, strings.NewReader(toolsListBody))
	var tools struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	decode(t, list, &tools)
	if len(tools.Result.Tools) != 4 {
		t.Errorf("tools = %+v, want 4", tools.Result.Tools)
	}
}

func TestHTTP_AuthAndSubscriptionErrors(t *testing.T) {
	s := newStack(t)
	_, unlinked := s.newAccountKey()
	outage := s.linkedKey("sub_outage", "")
	s.fake.SetResponseCode("sub_outage", http.StatusInternalServerError)
	canceled := s.linkedKey("sub_canceled", "canceled")

	cases := []struct {
		name   string
		key    string
		status int
		code   string
	}{
		{"no key", "", http.StatusUnauthorized, "INVALID_ACCOUNT_KEY"},
		{"unknown key", "mk_" + strings.Repeat("A", 43), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY"},
		{"unlinked account", unlinked, http.StatusForbidden, "SUBSCRIPTION_REQUIRED"},
		{"canceled subscription", canceled, http.StatusForbidden, "SUBSCRIPTION_REQUIRED"},
		{"paddle outage", outage, http.StatusServiceUnavailable, "SUBSCRIPTION_CHECK_UNAVAILABLE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := s.call(http.MethodPost, "/mcp", tc.key, strings.NewReader(initializeBody))
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if got := errorCode(t, resp); got != tc.code {
				t.Errorf("code = %q, want %s", got, tc.code)
			}
		})
	}
	if got := s.fake.Calls("sub_canceled"); got != 1 {
		t.Errorf("paddle calls for sub_canceled = %d, want 1", got)
	}
}

func paddedInitialize(size int) []byte {
	b := []byte(initializeBody)
	return append(b, bytes.Repeat([]byte(" "), size-len(b))...)
}

type unknownLengthReader struct{ r io.Reader }

func (u unknownLengthReader) Read(p []byte) (int, error) { return u.r.Read(p) }

func TestHTTP_EC27_BodyLimit(t *testing.T) {
	s := newStack(t)
	key := s.linkedKey("sub_active", "active")

	if resp := s.call(http.MethodPost, "/mcp", key, bytes.NewReader(paddedInitialize(wire.MaxBodyBytes))); resp.StatusCode != http.StatusOK {
		t.Errorf("exactly 64KB status = %d, want 200", resp.StatusCode)
	}
	before := s.fake.TotalCalls()
	over := s.call(http.MethodPost, "/mcp", key, bytes.NewReader(paddedInitialize(wire.MaxBodyBytes+1)))
	if over.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("64KB+1 status = %d, want 413", over.StatusCode)
	}
	if got := s.fake.TotalCalls(); got != before {
		t.Errorf("paddle calls grew from %d to %d for an oversized body", before, got)
	}
	chunked := s.call(http.MethodPost, "/mcp", key, unknownLengthReader{bytes.NewReader(paddedInitialize(2 * wire.MaxBodyBytes))})
	if chunked.StatusCode < 400 || chunked.StatusCode >= 500 {
		t.Errorf("chunked over 64KB status = %d, want 4xx", chunked.StatusCode)
	}
}

func TestHTTP_EC36_GetMCPNotAllowed(t *testing.T) {
	s := newStack(t)
	key := s.linkedKey("sub_active", "active")
	if got := s.call(http.MethodGet, "/mcp", key, nil).StatusCode; got != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp with valid key = %d, want 405", got)
	}
	if got := s.call(http.MethodGet, "/mcp", "", nil).StatusCode; got != http.StatusUnauthorized {
		t.Errorf("GET /mcp without key = %d, want 401", got)
	}
}

func TestHTTP_V1RoutesStillServed(t *testing.T) {
	s := newStack(t)
	if got := s.call(http.MethodGet, "/healthz", "", nil).StatusCode; got != http.StatusOK {
		t.Errorf("GET /healthz = %d, want 200", got)
	}
	_, key := s.newAccountKey()
	if got := s.call(http.MethodGet, "/v1/remote/kits/00000000-0000-4000-8000-000000000000", key, nil).StatusCode; got != http.StatusNotFound {
		t.Errorf("GET /v1/remote/kits/unknown = %d, want 404", got)
	}
}
