package account

import "errors"

var (
	ErrInvalidEmail    = errors.New("invalid email")
	ErrInvalidPassword = errors.New("invalid password")
	ErrEmailTaken      = errors.New("email already exists")
	ErrNotFound        = errors.New("account not found")
	ErrKeyNotFound     = errors.New("account key not found")
)
