package auth_test

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const panicSubID = "sub_01h8bx3q9z7k5m2n4p6r8t0v2w"

type panicFetcher struct {
	panicking atomic.Bool
	calls     atomic.Int32
}

func (f *panicFetcher) GetSubscription(context.Context, string) (paddle.Subscription, error) {
	f.calls.Add(1)
	if f.panicking.Load() {
		panic("boom: fetcher")
	}
	return paddle.Subscription{Status: "active", PriceIDs: []string{allowedPrice}}, nil
}

func newPanicVerifier(f *panicFetcher) (*auth.Verifier, *fakeClock, *syncBuffer) {
	clock := &fakeClock{now: t0}
	logs := &syncBuffer{}
	v := auth.NewVerifier(auth.VerifierConfig{
		Fetcher:         f,
		AllowedPriceIDs: []string{allowedPrice},
		Now:             clock.Now,
		Timeout:         testTimeout,
		Logger:          slog.New(slog.NewTextHandler(logs, nil)),
	})
	return v, clock, logs
}

func TestF01VerifierPanicWithoutCacheIsUnavailable(t *testing.T) {
	if !paddle.ValidSubscriptionID(panicSubID) {
		t.Fatalf("test subscription id %q is not valid", panicSubID)
	}
	f := &panicFetcher{}
	f.panicking.Store(true)
	v, _, logs := newPanicVerifier(f)

	if got := v.Check(context.Background(), panicSubID); got != auth.DecisionUnavailable {
		t.Fatalf("Check = %v, want unavailable", got)
	}
	out := logs.String()
	for _, want := range []string{"subscription check panicked", "boom: fetcher", "goroutine"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
	// Why: a panic is a failure, so FailureBackoff must stop a second fetch.
	if got := v.Check(context.Background(), panicSubID); got != auth.DecisionUnavailable {
		t.Fatalf("second Check = %v, want unavailable", got)
	}
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("fetcher calls = %d, want 1", n)
	}
}

func TestF01VerifierPanicReusesStaleVerdict(t *testing.T) {
	f := &panicFetcher{}
	v, clock, _ := newPanicVerifier(f)

	if got := v.Check(context.Background(), panicSubID); got != auth.DecisionAllow {
		t.Fatalf("first Check = %v, want allow", got)
	}
	clock.Advance(auth.FreshTTL + 1)
	f.panicking.Store(true)
	if got := v.Check(context.Background(), panicSubID); got != auth.DecisionAllow {
		t.Fatalf("Check after panic = %v, want stale allow", got)
	}
}
