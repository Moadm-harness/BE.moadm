package account

const (
	minPasswordBytes = 8
	// Why: bcrypt ignores everything after 72 bytes, so a longer password would be silently truncated.
	maxPasswordBytes = 72
)

// Password is a plaintext password that passed the length rule.
type Password struct {
	value string
}

// NewPassword validates a raw password.
func NewPassword(raw string) (Password, error) {
	if len(raw) < minPasswordBytes || len(raw) > maxPasswordBytes {
		return Password{}, ErrInvalidPassword
	}
	return Password{value: raw}, nil
}

// String returns the plaintext password.
func (p Password) String() string {
	return p.value
}
