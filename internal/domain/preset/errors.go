package preset

import "errors"

var (
	ErrFileTooLarge       = errors.New("preset file too large")
	ErrRepositoryNotFound = errors.New("repository or ref not found")
	ErrUpstreamFailed     = errors.New("repository host request failed")
)
