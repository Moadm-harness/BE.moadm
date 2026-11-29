package auth

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const (
	FreshTTL       = 5 * time.Minute
	StaleTTL       = time.Hour
	FailureBackoff = 30 * time.Second
	DefaultTimeout = 5 * time.Second
)

type Decision int

const (
	DecisionAllow Decision = iota + 1
	DecisionDeny
	DecisionUnavailable
)

func (d Decision) String() string {
	switch d {
	case DecisionAllow:
		return "allow"
	case DecisionDeny:
		return "deny"
	case DecisionUnavailable:
		return "unavailable"
	default:
		return "unknown"
	}
}

type SubscriptionFetcher interface {
	GetSubscription(ctx context.Context, id string) (paddle.Subscription, error)
}

type VerifierConfig struct {
	Fetcher         SubscriptionFetcher
	AllowedPriceIDs []string
	Now             func() time.Time
	Timeout         time.Duration
	Logger          *slog.Logger
}

type cacheEntry struct {
	decision  Decision
	fetchedAt time.Time
	failedAt  time.Time
}

// Verifier decides whether a subscription may use the API, caching Paddle verdicts per subscription id.
type Verifier struct {
	cfg     VerifierConfig
	allowed map[string]bool
	group   singleflight.Group

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewVerifier returns a Verifier. Zero Now, Timeout and Logger fall back to time.Now, DefaultTimeout and a discard logger.
func NewVerifier(cfg VerifierConfig) *Verifier {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	allowed := make(map[string]bool, len(cfg.AllowedPriceIDs))
	for _, id := range cfg.AllowedPriceIDs {
		allowed[id] = true
	}
	return &Verifier{cfg: cfg, allowed: allowed, cache: map[string]cacheEntry{}}
}

// Check returns the decision for subscriptionID. Verdicts younger than FreshTTL skip Paddle;
// on Paddle failure a verdict up to StaleTTL old is reused, otherwise DecisionUnavailable.
func (v *Verifier) Check(ctx context.Context, subscriptionID string) Decision {
	if !paddle.ValidSubscriptionID(subscriptionID) {
		v.cfg.Logger.ErrorContext(ctx, "stored subscription id has an invalid format")
		return DecisionDeny
	}
	if d, ok := v.cached(subscriptionID, v.cfg.Now()); ok {
		return d
	}
	ch := v.group.DoChan(subscriptionID, func() (val any, err error) {
		// Why: singleflight re-panics fn panics on a new goroutine, which kills the process;
		// treat a panic like a Paddle outage instead.
		defer func() {
			if p := recover(); p != nil {
				v.cfg.Logger.ErrorContext(ctx, "subscription check panicked", "panic", p, "stack", string(debug.Stack()))
				val, err = v.fail(subscriptionID, v.cfg.Now()), nil
			}
		}()
		if d, ok := v.cached(subscriptionID, v.cfg.Now()); ok {
			return d, nil
		}
		return v.fetch(ctx, subscriptionID), nil
	})
	select {
	case res := <-ch:
		return res.Val.(Decision)
	case <-ctx.Done():
		return DecisionUnavailable
	}
}

func (v *Verifier) cached(id string, now time.Time) (Decision, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	e, ok := v.cache[id]
	if !ok {
		return 0, false
	}
	if e.decision != 0 && now.Sub(e.fetchedAt) < FreshTTL {
		return e.decision, true
	}
	if !e.failedAt.IsZero() && now.Sub(e.failedAt) < FailureBackoff {
		return staleDecision(e, now), true
	}
	return 0, false
}

func staleDecision(e cacheEntry, now time.Time) Decision {
	if e.decision != 0 && now.Sub(e.fetchedAt) <= StaleTTL {
		return e.decision
	}
	return DecisionUnavailable
}

// Why: the Paddle call is shared by every waiter of the singleflight group,
// so it must not be cancelled when the request that started it goes away.
func (v *Verifier) fetch(ctx context.Context, id string) Decision {
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), v.cfg.Timeout)
	defer cancel()
	sub, err := v.cfg.Fetcher.GetSubscription(callCtx, id)
	now := v.cfg.Now()

	switch {
	case err == nil:
		return v.store(id, v.judge(sub), now)
	case errors.Is(err, paddle.ErrNotFound):
		return v.store(id, DecisionDeny, now)
	case errors.Is(err, paddle.ErrInvalidSubscriptionID):
		v.cfg.Logger.ErrorContext(ctx, "stored subscription id has an invalid format")
		return DecisionDeny
	case errors.Is(err, paddle.ErrUnauthorized):
		v.cfg.Logger.ErrorContext(ctx, "paddle rejected the API key; check MOADM_PADDLE_API_KEY and MOADM_PADDLE_ENV", "error", err)
	default:
		v.cfg.Logger.WarnContext(ctx, "paddle subscription check failed", "error", err)
	}
	return v.fail(id, now)
}

func (v *Verifier) judge(sub paddle.Subscription) Decision {
	if sub.Status != "active" && sub.Status != "trialing" {
		return DecisionDeny
	}
	for _, price := range sub.PriceIDs {
		if v.allowed[price] {
			return DecisionAllow
		}
	}
	return DecisionDeny
}

func (v *Verifier) store(id string, d Decision, now time.Time) Decision {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cache[id] = cacheEntry{decision: d, fetchedAt: now}
	return d
}

func (v *Verifier) fail(id string, now time.Time) Decision {
	v.mu.Lock()
	defer v.mu.Unlock()
	e := v.cache[id]
	e.failedAt = now
	v.cache[id] = e
	return staleDecision(e, now)
}
