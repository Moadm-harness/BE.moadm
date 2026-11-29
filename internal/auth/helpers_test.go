package auth_test

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const (
	paddleKey    = "pdl_test_key"
	allowedPrice = "pri_allowed"
	otherPrice   = "pri_other"
	testTimeout  = 200 * time.Millisecond
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type verifierEnv struct {
	verifier *auth.Verifier
	fake     *paddletest.Fake
	server   *httptest.Server
	clock    *fakeClock
	logs     *syncBuffer
}

func newVerifierEnv(t *testing.T, clientKey string) *verifierEnv {
	t.Helper()
	fake, srv := paddletest.NewServer(paddleKey)
	t.Cleanup(srv.Close)
	clock := &fakeClock{now: t0}
	logs := &syncBuffer{}
	client := paddle.NewClient(paddle.Config{APIKey: clientKey, BaseURL: srv.URL, HTTPClient: srv.Client()})
	v := auth.NewVerifier(auth.VerifierConfig{
		Fetcher:         client,
		AllowedPriceIDs: []string{allowedPrice},
		Now:             clock.Now,
		Timeout:         testTimeout,
		Logger:          slog.New(slog.NewTextHandler(logs, nil)),
	})
	if v == nil {
		t.Fatal("NewVerifier returned nil")
	}
	return &verifierEnv{verifier: v, fake: fake, server: srv, clock: clock, logs: logs}
}

func blockPaddle(t *testing.T, fake *paddletest.Fake) {
	t.Helper()
	gate := make(chan struct{})
	fake.SetGate(gate)
	t.Cleanup(func() { close(gate) })
}
