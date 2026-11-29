package auth

import "time"

// TokenIssuer signs and verifies HS256 access tokens.
type TokenIssuer struct {
	secret []byte
	now    func() time.Time
}

// NewTokenIssuer returns a TokenIssuer that uses now for issue and expiry checks.
func NewTokenIssuer(secret []byte, now func() time.Time) *TokenIssuer {
	return nil
}

// Issue returns a signed access token for userID.
func (t *TokenIssuer) Issue(userID string) (string, error) {
	return "", nil
}

// Verify returns the user ID of a valid access token.
func (t *TokenIssuer) Verify(token string) (string, error) {
	return "", nil
}
