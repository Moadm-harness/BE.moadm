package account

import (
	"net/mail"
	"strings"
)

const maxEmailBytes = 254

// Email is a normalized account email address.
type Email struct {
	value string
}

// NewEmail validates and normalizes a raw email address.
func NewEmail(raw string) (Email, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > maxEmailBytes || !isASCII(s) {
		return Email{}, ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(s)
	// Why: ParseAddress also accepts "Name <a@b.c>" and comments; only a bare address that parses to itself is allowed.
	if err != nil || addr.Name != "" || addr.Address != s {
		return Email{}, ErrInvalidEmail
	}
	return Email{value: s}, nil
}

// String returns the normalized email address.
func (e Email) String() string {
	return e.value
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
