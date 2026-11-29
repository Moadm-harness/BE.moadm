package auth_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

type countingFetcher struct{ calls atomic.Int32 }

func (f *countingFetcher) GetSubscription(context.Context, string) (paddle.Subscription, error) {
	f.calls.Add(1)
	return paddle.Subscription{Status: "active", PriceIDs: []string{allowedPrice}}, nil
}

func TestMiddleware_Q1_InvalidStoredSubscriptionIDDeniedWithoutPaddle(t *testing.T) {
	ctx := context.Background()
	const badSub = "sub_X/../a"
	key := testKey("Q")

	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("sqlitedb.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlitedb.Migrate(ctx, db, auth.Migrations); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	store := auth.NewSQLiteKeyStore(db)
	if _, err := store.Create(ctx, auth.NewKey{Hash: auth.Hash(key), Prefix: auth.Prefix(key), SubscriptionID: badSub, Label: "bad"}, t0); err != nil {
		t.Fatalf("Create: %v", err)
	}

	fetcher := &countingFetcher{}
	logs := &syncBuffer{}
	clock := &fakeClock{now: t0}
	verifier := auth.NewVerifier(auth.VerifierConfig{
		Fetcher:         fetcher,
		AllowedPriceIDs: []string{allowedPrice},
		Now:             clock.Now,
		Timeout:         testTimeout,
		Logger:          slog.New(slog.NewTextHandler(logs, nil)),
	})
	hits := 0
	handler := auth.Middleware(store, verifier, nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))

	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
		req.Header.Set("Authorization", bearer(key))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		requireStatusBody(t, rec, http.StatusForbidden, "subscription required")
		if n := fetcher.calls.Load(); n != 0 {
			t.Fatalf("request %d: fetcher calls = %d, want 0", i+1, n)
		}
	}
	if hits != 0 {
		t.Errorf("next handler called %d times, want 0", hits)
	}
	if !strings.Contains(logs.String(), "stored subscription id has an invalid format") {
		t.Errorf("log missing invalid format error:\n%s", logs.String())
	}
}
