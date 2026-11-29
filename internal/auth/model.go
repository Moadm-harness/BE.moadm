package auth

import "time"

// User is a registered account.
type User struct {
	ID        string
	Email     string
	CreatedAt time.Time
}

// TokenPair is the access and refresh token issued at login or refresh.
type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
}
