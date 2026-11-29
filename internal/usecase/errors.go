package usecase

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrInvalidAccountKey  = errors.New("invalid account key")
	ErrServiceBusy        = errors.New("service busy")
	ErrKeyDecrypt         = errors.New("stored account key cannot be decrypted")
	ErrEmailNotVerified   = errors.New("email not verified")
)

var (
	ErrSubscriptionRequired = errors.New("subscription required")
	ErrPaymentProvider      = errors.New("payment provider error")
	ErrInvalidPayload       = errors.New("invalid webhook payload")

	// ErrSubscriptionOwnedByOther is returned by Backfill when the Paddle subscription is stored under another account.
	ErrSubscriptionOwnedByOther = errors.New("subscription stored under another account")
)

func waitError(err error) error {
	// Why: only the wait limit maps to 503; a client that hung up (context.Canceled) is not "busy".
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrServiceBusy, err)
	}
	return err
}
