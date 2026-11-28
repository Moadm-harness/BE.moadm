package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/httpserver"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/paddle/paddletest"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/mcptool"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/store"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

const (
	paddleKey    = "pdl_test_key"
	allowedPrice = "pri_allowed"
)

var validKey = auth.KeyPrefix + strings.Repeat("A", 43)

const initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type emptyRepo struct{}

func (emptyRepo) List(context.Context, saasinfo.Category) ([]saasinfo.Provider, error) {
	return nil, nil
}
func (emptyRepo) Get(context.Context, string) (saasinfo.Provider, error) {
	return saasinfo.Provider{}, saasinfo.ErrNotFound
}
func (emptyRepo) GetMany(context.Context, []string) ([]saasinfo.Provider, error) { return nil, nil }
func (emptyRepo) Search(context.Context, saasinfo.ReviewFilter) ([]saasinfo.Review, error) {
	return nil, nil
}

func mcpHandler(t *testing.T, repo saasinfo.Repository) http.Handler {
	t.Helper()
	srv := mcptool.NewServer(saasinfo.NewService(repo), discardLogger())
	if srv == nil {
		t.Fatal("mcptool.NewServer returned nil")
	}
	h := httpserver.NewMCPHandler(srv, discardLogger())
	if h == nil {
		t.Fatal("httpserver.NewMCPHandler returned nil")
	}
	return h
}

func serve(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	if h == nil {
		t.Fatal("httpserver.NewHandler returned nil")
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func fullStack(t *testing.T) *httptest.Server {
	t.Helper()
	ctx := context.Background()
	fake, paddleSrv := paddletest.NewServer(paddleKey)
	t.Cleanup(paddleSrv.Close)
	fake.SetSubscription("sub_active", "active", allowedPrice)

	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "http.db"))
	if err != nil || db == nil {
		t.Fatalf("sqlitedb.Open = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	migrations := append(append([]sqlitedb.Migration{}, store.Migrations...), auth.Migrations...)
	if err := sqlitedb.Migrate(ctx, db, migrations); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	keys := auth.NewSQLiteKeyStore(db)
	if _, err := keys.Create(ctx, auth.NewKey{Hash: auth.Hash(validKey), Prefix: auth.Prefix(validKey), SubscriptionID: "sub_active", Label: "t"}, time.Now()); err != nil {
		t.Fatalf("create key: %v", err)
	}
	verifier := auth.NewVerifier(auth.VerifierConfig{
		Fetcher:         paddle.NewClient(paddle.Config{APIKey: paddleKey, BaseURL: paddleSrv.URL, HTTPClient: paddleSrv.Client()}),
		AllowedPriceIDs: []string{allowedPrice},
		Now:             time.Now,
		Timeout:         2 * time.Second,
		Logger:          discardLogger(),
	})
	mw := auth.Middleware(keys, verifier, discardLogger())
	if mw == nil {
		t.Fatal("auth.Middleware returned nil")
	}
	repo := store.New(db)
	return serve(t, httpserver.NewHandler(discardLogger(), mw, httpserver.Mount{Pattern: "/mcp", Handler: mcpHandler(t, repo)}))
}

type countingAuth struct{ calls atomic.Int32 }

func (c *countingAuth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.calls.Add(1)
		next.ServeHTTP(w, r)
	})
}

func post(t *testing.T, url string, body io.Reader, key string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestHTTP_AC01_InitializeWithValidKey(t *testing.T) {
	ts := fullStack(t)
	resp := post(t, ts.URL+"/mcp", strings.NewReader(initializeBody), validKey)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body %q, want 200", resp.StatusCode, body)
	}
	var msg struct {
		Result struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&msg); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if msg.Result.ServerInfo.Name != "saas-info" {
		t.Errorf("serverInfo.name = %q, want saas-info", msg.Result.ServerInfo.Name)
	}
}

func TestHTTP_AC09_HealthzWithoutAuth(t *testing.T) {
	counter := &countingAuth{}
	ts := serve(t, httpserver.NewHandler(discardLogger(), counter.middleware))
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if n := counter.calls.Load(); n != 0 {
		t.Errorf("auth middleware called %d times for /healthz, want 0", n)
	}
}

func paddedInitialize(size int) []byte {
	b := []byte(initializeBody)
	return append(b, bytes.Repeat([]byte(" "), size-len(b))...)
}

type unknownLengthReader struct{ r io.Reader }

func (u unknownLengthReader) Read(p []byte) (int, error) { return u.r.Read(p) }

func TestHTTP_EC27_BodyLimit(t *testing.T) {
	newTS := func(t *testing.T) (*httptest.Server, *countingAuth) {
		counter := &countingAuth{}
		h := httpserver.NewHandler(discardLogger(), counter.middleware, httpserver.Mount{Pattern: "/mcp", Handler: mcpHandler(t, emptyRepo{})})
		return serve(t, h), counter
	}

	t.Run("exactly 1MB accepted", func(t *testing.T) {
		ts, _ := newTS(t)
		resp := post(t, ts.URL+"/mcp", bytes.NewReader(paddedInitialize(httpserver.MaxBodyBytes)), "")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status = %d, want 200", resp.StatusCode)
		}
	})
	t.Run("1MB plus 1 rejected before auth", func(t *testing.T) {
		ts, counter := newTS(t)
		resp := post(t, ts.URL+"/mcp", bytes.NewReader(paddedInitialize(httpserver.MaxBodyBytes+1)), "")
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, want 413", resp.StatusCode)
		}
		if n := counter.calls.Load(); n != 0 {
			t.Errorf("auth middleware called %d times, want 0", n)
		}
	})
	t.Run("chunked over 1MB rejected", func(t *testing.T) {
		ts, _ := newTS(t)
		body := unknownLengthReader{bytes.NewReader(paddedInitialize(2 * httpserver.MaxBodyBytes))}
		resp := post(t, ts.URL+"/mcp", body, "")
		if resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("status = %d, want 4xx", resp.StatusCode)
		}
	})
}

func TestHTTP_EC36_GetMCPNotAllowed(t *testing.T) {
	ts := fullStack(t)
	get := func(key string) int {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp", nil)
		req.Header.Set("Accept", "text/event-stream")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /mcp: %v", err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := get(validKey); got != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp with valid key = %d, want 405", got)
	}
	if got := get(""); got != http.StatusUnauthorized {
		t.Errorf("GET /mcp without key = %d, want 401", got)
	}
}
