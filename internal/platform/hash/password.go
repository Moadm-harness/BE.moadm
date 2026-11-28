package hash

import "context"

// Limiter caps how many bcrypt computations run at the same time.
type Limiter struct{}

// NewLimiter returns a limiter that allows size concurrent holders.
func NewLimiter(size int) *Limiter {
	return nil
}

// Acquire waits for a free slot until ctx is done.
func (l *Limiter) Acquire(ctx context.Context) error {
	return nil
}

// Release frees a slot taken by Acquire.
func (l *Limiter) Release() {}
