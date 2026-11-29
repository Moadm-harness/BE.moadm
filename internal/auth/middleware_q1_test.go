package auth_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

type countingFetcher struct{ calls atomic.Int32 }

func (f *countingFetcher) GetSubscription(context.Context, string) (paddle.Subscription, error) {
	f.calls.Add(1)
	return paddle.Subscription{Status: "active", PriceIDs: []string{allowedPrice}}, nil
}

func TestMiddleware_Q1_InvalidStoredSubscriptionIDDeniedWithoutPaddle(t *testing.T) {
	const badSub = "sub_X/../a"
	const acc = "bad"

	db := openAppDB(t)
	insertAccount(t, db, acc)
	// Why: Link rejects this id, so the row is written directly to model a hand-edited DB.
	if _, err := db.Exec(`INSERT INTO account_subscriptions (account_id, subscription_id, created_at, updated_at) VALUES (?, ?, 'x', 'x')`,
		acc, badSub); err != nil {
		t.Fatalf("insert link: %v", err)
	}
	store := auth.NewSQLiteSubscriptionStore(db)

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
	handler := auth.RequireSubscription(store, verifier, nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))

	for i := range 2 {
		requireStatusCode(t, serveAs(handler, acc), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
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
