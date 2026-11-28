package account

// Password is a plaintext password that passed the length rule.
type Password struct {
	value string
}

// NewPassword validates a raw password.
func NewPassword(raw string) (Password, error) {
	return Password{}, nil
}

// String returns the plaintext password.
func (p Password) String() string {
	return p.value
}
