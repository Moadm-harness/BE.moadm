package token

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	issuer      = "moadm"
	tokenTTL    = 24 * time.Hour
	clockLeeway = 30 * time.Second
)

// ErrInvalidToken means the access token failed verification.
var ErrInvalidToken = errors.New("invalid access token")

// JWT issues and verifies HS256 access tokens.
type JWT struct {
	secret []byte
}

// NewJWT returns a JWT signer that uses secret.
func NewJWT(secret string) *JWT {
	return &JWT{secret: []byte(secret)}
}

// TTL is how long an issued token stays valid.
func (j *JWT) TTL() time.Duration {
	return tokenTTL
}

// Issue signs a token for accountID that is valid from now for TTL.
func (j *JWT) Issue(accountID string, now time.Time) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   accountID,
		Issuer:    issuer,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(j.secret)
	if err != nil {
		return "", fmt.Errorf("sign access token: %w", err)
	}
	return signed, nil
}

// Verify checks raw at now and returns the account ID in its subject.
func (j *JWT) Verify(raw string, now time.Time) (string, error) {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuer(issuer),
		jwt.WithLeeway(clockLeeway),
		jwt.WithTimeFunc(func() time.Time { return now }),
	)
	var claims jwt.RegisteredClaims
	if _, err := parser.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return j.secret, nil }); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if !IsUUID(claims.Subject) {
		return "", fmt.Errorf("%w: subject is not a uuid", ErrInvalidToken)
	}
	return claims.Subject, nil
}
