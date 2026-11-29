package preset

import "errors"

var (
	ErrNotFound              = errors.New("preset not found")
	ErrVersionNotFound       = errors.New("preset version not found")
	ErrNotOwner              = errors.New("preset belongs to another seller")
	ErrVersionPending        = errors.New("preset already has a pending version")
	ErrVersionNotPending     = errors.New("preset version is not pending")
	ErrInvalidTitle          = errors.New("invalid preset title")
	ErrInvalidDescription    = errors.New("invalid preset description")
	ErrInvalidPrice          = errors.New("invalid preset price")
	ErrInvalidRejectReason   = errors.New("invalid reject reason")
	ErrFileTooLarge          = errors.New("preset file too large")
	ErrInvalidFile           = errors.New("preset file is not an accepted zip archive")
	ErrRepositoryNotFound    = errors.New("repository or ref not found")
	ErrUpstreamFailed        = errors.New("repository host request failed")
	ErrInvalidRepository     = errors.New("invalid repository url or ref")
	ErrUnsupportedSourceType = errors.New("unsupported source type")
)
