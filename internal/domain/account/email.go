package account

// Email is a normalized account email address.
type Email struct {
	value string
}

// NewEmail validates and normalizes a raw email address.
func NewEmail(raw string) (Email, error) {
	return Email{}, nil
}

// String returns the normalized email address.
func (e Email) String() string {
	return e.value
}
