package account

import "time"

// Account is a registered user.
type Account struct {
	ID           string
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// Key is the stored form of an account key. The raw key is never stored.
type Key struct {
	AccountID  string
	Hash       string
	Ciphertext []byte
	Prefix     string
	CreatedAt  time.Time
}
