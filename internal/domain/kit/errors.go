package kit

import "errors"

var (
	ErrInvalidKitName = errors.New("invalid kit name")
	ErrNotFound       = errors.New("kit not found")
	ErrLimitExceeded  = errors.New("kit limit exceeded")
)
