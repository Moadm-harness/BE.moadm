package saasinfo

import "errors"

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
)

type NotFoundError struct {
	Missing []string
	Valid   []string
}

func (e *NotFoundError) Error() string { return "" }

func (e *NotFoundError) Is(target error) bool { return false }
