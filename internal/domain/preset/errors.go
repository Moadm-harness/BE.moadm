package preset

import "errors"

var (
	ErrFileTooLarge          = errors.New("preset file too large")
	ErrInvalidFile           = errors.New("preset file is not an accepted zip archive")
	ErrRepositoryNotFound    = errors.New("repository or ref not found")
	ErrUpstreamFailed        = errors.New("repository host request failed")
	ErrInvalidRepository     = errors.New("invalid repository url or ref")
	ErrUnsupportedSourceType = errors.New("unsupported source type")
)
