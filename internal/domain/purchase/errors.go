package purchase

import "errors"

var (
	ErrInvalidSignature = errors.New("invalid payment webhook signature")
	ErrOwnPreset        = errors.New("seller cannot buy their own preset")
	ErrAlreadyPurchased = errors.New("preset already purchased")
	ErrPresetChanged    = errors.New("preset changed while it was being bought")
	ErrPaymentFailed    = errors.New("payment transaction could not be created")
	ErrPaymentDisabled  = errors.New("payments are turned off on this server")
	ErrActiveExists     = errors.New("buyer already has a pending or paid purchase of the preset")
)
