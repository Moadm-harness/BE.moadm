package auth

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

var (
	ErrInvalidEmail        = errors.New("auth: invalid email")
	ErrTooManyRequests     = errors.New("auth: too many requests")
	ErrInvalidMagicLink    = errors.New("auth: invalid magic link")
	ErrInvalidRefreshToken = errors.New("auth: invalid refresh token")
	ErrMailSendFailed      = errors.New("auth: mail send failed")
)

var errorMappings = []httpx.ErrorMapping{
	{Err: ErrInvalidEmail, Status: http.StatusBadRequest, Code: "INVALID_EMAIL", Message: "The email address is not valid."},
	{Err: ErrTooManyRequests, Status: http.StatusTooManyRequests, Code: "TOO_MANY_REQUESTS", Message: "Wait a minute before you ask for a new login link."},
	{Err: ErrInvalidMagicLink, Status: http.StatusUnauthorized, Code: "INVALID_MAGIC_LINK", Message: "The login link is not valid, was already used, or has expired."},
	{Err: ErrInvalidRefreshToken, Status: http.StatusUnauthorized, Code: "INVALID_REFRESH_TOKEN", Message: "The refresh token is not valid."},
	{Err: ErrMailSendFailed, Status: http.StatusBadGateway, Code: "MAIL_SEND_FAILED", Message: "The login mail could not be sent. Try again later."},
}
