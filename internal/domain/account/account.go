package account

import "time"

// Account is a registered user.
type Account struct {
	ID           string
	Email        string
	PasswordHash string
	CreatedAt    time.Time
	// EmailVerifiedAt is the zero time until the owner opens the verification link.
	EmailVerifiedAt time.Time
}

// Verified reports whether the owner has proved control of the email.
func (a Account) Verified() bool { return !a.EmailVerifiedAt.IsZero() }

// Key is the stored form of an account key. The raw key is never stored.
type Key struct {
	AccountID  string
	Hash       string
	Ciphertext []byte
	Prefix     string
	CreatedAt  time.Time
}
