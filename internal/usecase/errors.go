package usecase

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrInvalidAccountKey  = errors.New("invalid account key")
	ErrServiceBusy        = errors.New("service busy")
	ErrKeyDecrypt         = errors.New("stored account key cannot be decrypted")
	ErrEmailNotVerified   = errors.New("email not verified")
)

var (
	ErrSubscriptionRequired = errors.New("subscription required")
	ErrPaymentProvider      = errors.New("payment provider error")
	ErrInvalidSignature     = errors.New("invalid webhook signature")
	ErrInvalidPayload       = errors.New("invalid webhook payload")
)

func hashingError(err error) error {
	// Why: only the wait limit maps to 503; a client that hung up (context.Canceled) is not "busy".
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrServiceBusy, err)
	}
	return err
}
