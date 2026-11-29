package app_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/app"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

const (
	paddleTestKey = "pdl_test_key"
	allowedPrice  = "pri_allowed"
	otherPrice    = "pri_other"
)

// checkerSlot lets a test build the real checker after newEnv has opened the database.
type checkerSlot struct {
	mu sync.Mutex
	c  subscription.Checker
}

func (s *checkerSlot) set(c subscription.Checker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c = c
}

func (s *checkerSlot) Allow(ctx context.Context, userID, tool string) (bool, error) {
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	if c == nil {
		return false, errors.New("checkerSlot: no checker set")
	}
	return c.Allow(ctx, userID, tool)
}

type paddleEnv struct {
	*env
	paddle *paddletest.Fake
	subs   *store.Subscriptions
}

// newPaddleEnv uses the checker of app.NewSubscription with a fake Paddle server and the env's fake clock.
func newPaddleEnv(t *testing.T, opts ...envOption) *paddleEnv {
	t.Helper()
	fake, srv := paddletest.NewServer(paddleTestKey)
	t.Cleanup(srv.Close)
	slot := &checkerSlot{}
	e := newEnv(t, append(opts, withSubscription(slot))...)
	cfg := e.cfg
	cfg.Paddle = config.PaddleConfig{APIKey: paddleTestKey, AllowedPriceIDs: []string{allowedPrice}, Env: "sandbox", BaseURL: srv.URL}
	slot.set(app.NewSubscription(cfg, e.db, e.clock.Now, slog.Default()))
	return &paddleEnv{env: e, paddle: fake, subs: store.NewSubscriptions(e.db)}
}

func (p *paddleEnv) link(t *testing.T, email, subscriptionID string) {
	t.Helper()
	if err := p.subs.Link(context.Background(), email, subscriptionID, p.clock.Now()); err != nil {
		t.Fatalf("link %s to %s: %v", email, subscriptionID, err)
	}
}
