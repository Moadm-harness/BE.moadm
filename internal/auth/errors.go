package auth

import "errors"

var (
	ErrInvalidEmail        = errors.New("auth: invalid email")
	ErrTooManyRequests     = errors.New("auth: too many requests")
	ErrInvalidMagicLink    = errors.New("auth: invalid magic link")
	ErrInvalidRefreshToken = errors.New("auth: invalid refresh token")
	ErrMailSendFailed      = errors.New("auth: mail send failed")
)
