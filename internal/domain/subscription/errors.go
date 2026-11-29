package subscription

import "errors"

var (
	ErrNotFound                     = errors.New("subscription not found")
	ErrCancellationAlreadyScheduled = errors.New("cancellation already scheduled")
	ErrNoScheduledCancellation      = errors.New("no scheduled cancellation")
	ErrSameInterval                 = errors.New("same interval")
	ErrNotChangeable                = errors.New("subscription not changeable")
	ErrInvalidInterval              = errors.New("invalid interval")
)
