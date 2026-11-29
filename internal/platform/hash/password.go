package hash

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const dummyHashInput = "moadm-dummy-password"

// Limiter caps how many bcrypt computations run at the same time.
type Limiter struct {
	slots chan struct{}
}

// NewLimiter returns a limiter that allows size concurrent holders.
func NewLimiter(size int) *Limiter {
	return &Limiter{slots: make(chan struct{}, max(size, 1))}
}

// Acquire waits for a free slot until ctx is done.
func (l *Limiter) Acquire(ctx context.Context) error {
	select {
	case l.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Release frees a slot taken by Acquire.
func (l *Limiter) Release() {
	<-l.slots
}

// Hasher runs bcrypt behind a Limiter and gives up waiting after a timeout.
type Hasher struct {
	cost    int
	limiter *Limiter
	wait    time.Duration
	dummy   []byte
}

// NewHasher returns a Hasher with a dummy hash of the same cost for failed logins.
func NewHasher(cost int, limiter *Limiter, wait time.Duration) (*Hasher, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte(dummyHashInput), cost)
	if err != nil {
		return nil, fmt.Errorf("create dummy password hash: %w", err)
	}
	return &Hasher{cost: cost, limiter: limiter, wait: wait, dummy: dummy}, nil
}

// Hash returns the bcrypt hash of password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.limiter.Release()
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), h.cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hashed), nil
}

// Compare reports whether password matches hashed.
func (h *Hasher) Compare(ctx context.Context, hashed, password string) (bool, error) {
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.limiter.Release()
	err := bcrypt.CompareHashAndPassword([]byte(hashed), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("compare password: %w", err)
	}
	return true, nil
}

// CompareDummy costs the same as Compare so a failed login does not show whether the email exists.
func (h *Hasher) CompareDummy(ctx context.Context) error {
	if err := h.acquire(ctx); err != nil {
		return err
	}
	defer h.limiter.Release()
	_ = bcrypt.CompareHashAndPassword(h.dummy, []byte(dummyHashInput+"-mismatch"))
	return nil
}

func (h *Hasher) acquire(ctx context.Context) error {
	waitCtx, cancel := context.WithTimeout(ctx, h.wait)
	defer cancel()
	if err := h.limiter.Acquire(waitCtx); err != nil {
		return fmt.Errorf("wait for password hashing: %w", err)
	}
	return nil
}
