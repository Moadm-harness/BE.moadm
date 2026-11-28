package auth_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
)

const sub = "sub_active"

func check(t *testing.T, env *verifierEnv, want auth.Decision) {
	t.Helper()
	if got := env.verifier.Check(context.Background(), sub); got != want {
		t.Fatalf("Check = %v, want %v", got, want)
	}
}

func wantCalls(t *testing.T, env *verifierEnv, want int) {
	t.Helper()
	if got := env.fake.Calls(sub); got != want {
		t.Fatalf("paddle calls = %d, want %d", got, want)
	}
}

func TestVerifier_AC11_FreshBoundary(t *testing.T) {
	t.Run("within 5 minutes uses cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(5*time.Minute - time.Nanosecond)
		check(t, env, auth.DecisionAllow)
		wantCalls(t, env, 1)
	})
	t.Run("exactly 5 minutes calls paddle", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(5 * time.Minute)
		check(t, env, auth.DecisionAllow)
		wantCalls(t, env, 2)
	})
}

func TestVerifier_EC21_StaleCacheOnOutage(t *testing.T) {
	t.Run("5xx uses allow cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(6 * time.Minute)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionAllow)
		wantCalls(t, env, 2)
	})
	t.Run("5xx uses deny cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "canceled", allowedPrice)
		check(t, env, auth.DecisionDeny)
		env.clock.Advance(6 * time.Minute)
		env.fake.SetResponseCode(sub, http.StatusServiceUnavailable)
		check(t, env, auth.DecisionDeny)
	})
	t.Run("timeout uses cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(6 * time.Minute)
		blockPaddle(t, env.fake)
		check(t, env, auth.DecisionAllow)
	})
	t.Run("exactly 1 hour old cache is used", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(time.Hour)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionAllow)
	})
}

func TestVerifier_EC22_OutageWithoutUsableCache(t *testing.T) {
	t.Run("5xx without cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionUnavailable)
	})
	t.Run("timeout without cache", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		blockPaddle(t, env.fake)
		check(t, env, auth.DecisionUnavailable)
	})
	t.Run("cache older than 1 hour", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(time.Hour + time.Nanosecond)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionUnavailable)
	})
}

func TestVerifier_EC28_PaddleAuthError(t *testing.T) {
	t.Run("401 without cache is unavailable and logged", func(t *testing.T) {
		env := newVerifierEnv(t, "wrong_key")
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionUnavailable)
		if !strings.Contains(env.logs.String(), "level=ERROR") {
			t.Errorf("logs = %q, want an ERROR entry", env.logs.String())
		}
	})
	t.Run("403 with cache uses cache and is logged", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(6 * time.Minute)
		env.fake.SetResponseCode(sub, http.StatusForbidden)
		check(t, env, auth.DecisionAllow)
		if !strings.Contains(env.logs.String(), "level=ERROR") {
			t.Errorf("logs = %q, want an ERROR entry", env.logs.String())
		}
	})
}

func TestVerifier_EC29_RateLimitedUsesCache(t *testing.T) {
	env := newVerifierEnv(t, paddleKey)
	env.fake.SetSubscription(sub, "active", allowedPrice)
	check(t, env, auth.DecisionAllow)
	env.clock.Advance(30 * time.Minute)
	env.fake.SetResponseCode(sub, http.StatusTooManyRequests)
	check(t, env, auth.DecisionAllow)
	wantCalls(t, env, 2)
}

func TestVerifier_EC30_ConcurrentRequestsCallPaddleOnce(t *testing.T) {
	env := newVerifierEnv(t, paddleKey)
	env.fake.SetSubscription(sub, "active", allowedPrice)
	gate := make(chan struct{})
	env.fake.SetGate(gate)
	released := false
	t.Cleanup(func() {
		if !released {
			close(gate)
		}
	})

	const n = 10
	results := make([]auth.Decision, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = env.verifier.Check(context.Background(), sub)
		}(i)
	}

	deadline := time.Now().Add(2 * time.Second)
	for env.fake.Calls(sub) < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	released = true
	wg.Wait()

	wantCalls(t, env, 1)
	for i, d := range results {
		if d != auth.DecisionAllow {
			t.Errorf("result[%d] = %v, want allow", i, d)
		}
	}
}

func TestVerifier_EC35_DenyIsCached(t *testing.T) {
	env := newVerifierEnv(t, paddleKey)
	env.fake.SetSubscription(sub, "canceled", allowedPrice)
	check(t, env, auth.DecisionDeny)
	env.clock.Advance(4 * time.Minute)
	check(t, env, auth.DecisionDeny)
	wantCalls(t, env, 1)
}

func TestVerifier_EC37_FailureBackoff(t *testing.T) {
	t.Run("no cache: skip paddle for 30 seconds", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionUnavailable)
		env.clock.Advance(10 * time.Second)
		check(t, env, auth.DecisionUnavailable)
		wantCalls(t, env, 1)
		env.clock.Advance(21 * time.Second)
		check(t, env, auth.DecisionUnavailable)
		wantCalls(t, env, 2)
	})
	t.Run("cache during backoff then cache expires", func(t *testing.T) {
		env := newVerifierEnv(t, paddleKey)
		env.fake.SetSubscription(sub, "active", allowedPrice)
		check(t, env, auth.DecisionAllow)
		env.clock.Advance(time.Hour - 10*time.Second)
		env.fake.SetResponseCode(sub, http.StatusInternalServerError)
		check(t, env, auth.DecisionAllow)
		wantCalls(t, env, 2)
		env.clock.Advance(5 * time.Second)
		check(t, env, auth.DecisionAllow)
		wantCalls(t, env, 2)
		env.clock.Advance(10 * time.Second)
		check(t, env, auth.DecisionUnavailable)
		wantCalls(t, env, 2)
	})
}
