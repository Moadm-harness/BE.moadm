package hash_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
)

func newHasher(t *testing.T, limiter *hash.Limiter, wait time.Duration) *hash.Hasher {
	t.Helper()
	h, err := hash.NewHasher(bcrypt.MinCost, limiter, wait)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	return h
}

func TestQR03_Hasher_HashAndCompare(t *testing.T) {
	h := newHasher(t, hash.NewLimiter(2), time.Second)
	ctx := context.Background()
	first, err := h.Hash(ctx, "password-1234")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	second, err := h.Hash(ctx, "password-1234")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if first == "password-1234" || first == second {
		t.Errorf("hashes %q and %q should be salted and differ from the password", first, second)
	}
	if ok, err := h.Compare(ctx, first, "password-1234"); err != nil || !ok {
		t.Errorf("Compare(right password) = %v, %v, want true", ok, err)
	}
	if ok, err := h.Compare(ctx, first, "other-password"); err != nil || ok {
		t.Errorf("Compare(wrong password) = %v, %v, want false and no error", ok, err)
	}
	if _, err := h.Compare(ctx, "not-a-bcrypt-hash", "password-1234"); err == nil {
		t.Error("Compare accepted a malformed hash")
	}
	if err := h.CompareDummy(ctx); err != nil {
		t.Errorf("CompareDummy: %v", err)
	}
}

func TestQR03_Hasher_GivesUpAfterWaitDeadline(t *testing.T) {
	limiter := hash.NewLimiter(1)
	h := newHasher(t, limiter, 20*time.Millisecond)
	if err := limiter.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	ctx := context.Background()
	if _, err := h.Hash(ctx, "password-1234"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Hash while full = %v, want DeadlineExceeded", err)
	}
	if _, err := h.Compare(ctx, "x", "y"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Compare while full = %v, want DeadlineExceeded", err)
	}
	if err := h.CompareDummy(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("CompareDummy while full = %v, want DeadlineExceeded", err)
	}

	limiter.Release()
	if err := h.CompareDummy(ctx); err != nil {
		t.Errorf("CompareDummy after Release: %v, want it to run", err)
	}
}

func TestQR03_Hasher_CanceledContextIsNotDeadline(t *testing.T) {
	limiter := hash.NewLimiter(1)
	h := newHasher(t, limiter, time.Minute)
	if err := limiter.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.CompareDummy(ctx)
	if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("CompareDummy with a canceled context = %v, want Canceled and not DeadlineExceeded", err)
	}
}

func TestQR03_Limiter_AcquireRelease(t *testing.T) {
	l := hash.NewLimiter(2)
	ctx := context.Background()
	for range 2 {
		if err := l.Acquire(ctx); err != nil {
			t.Fatalf("Acquire: %v", err)
		}
	}

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := l.Acquire(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Acquire on a full limiter = %v, want DeadlineExceeded", err)
	}

	l.Release()
	if err := l.Acquire(ctx); err != nil {
		t.Errorf("Acquire after Release: %v", err)
	}
}

func TestQR03_Limiter_WaiterGetsSlotOnRelease(t *testing.T) {
	l := hash.NewLimiter(1)
	if err := l.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got <- l.Acquire(ctx)
	}()
	l.Release()
	select {
	case err := <-got:
		if err != nil {
			t.Errorf("waiting Acquire = %v, want success after Release", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiting Acquire never returned")
	}
}

func TestQR03_Limiter_SizeBelowOneStillHasOneSlot(t *testing.T) {
	l := hash.NewLimiter(0)
	if err := l.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire on NewLimiter(0): %v", err)
	}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := l.Acquire(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("second Acquire = %v, want DeadlineExceeded (exactly one slot)", err)
	}
}
