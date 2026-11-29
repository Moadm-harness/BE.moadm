package subscription

import "errors"

var (
	ErrNotFound                     = errors.New("subscription: not found")
	ErrCancellationAlreadyScheduled = errors.New("subscription: cancellation already scheduled")
	ErrNoScheduledCancellation      = errors.New("subscription: no scheduled cancellation")
	ErrInvalidInterval              = errors.New("subscription: invalid interval")
	ErrSameInterval                 = errors.New("subscription: same interval")
	ErrNotChangeable                = errors.New("subscription: not changeable")
	ErrPaymentProvider              = errors.New("subscription: payment provider error")
	ErrSubscriptionRequired         = errors.New("subscription: subscription required")
)
