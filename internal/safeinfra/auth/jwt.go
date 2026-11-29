package auth

import (
	"context"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Audience is the aud claim of browser access tokens.
const Audience = "safeinfra-web"

var errNoSubject = errors.New("auth: token has no subject")

// JWT issues and verifies HS256 browser access tokens.
type JWT struct {
	secret []byte
	issuer string
	now    func() time.Time
}

// NewJWT returns a JWT signer. issuer is the iss claim; now is also used for expiry checks.
func NewJWT(secret []byte, issuer string, now func() time.Time) *JWT {
	return &JWT{secret: secret, issuer: issuer, now: now}
}

// Issue returns a signed access token for userID that expires after AccessTTL.
func (j *JWT) Issue(userID string) (string, error) {
	now := j.now()
	claims := jwt.RegisteredClaims{
		Issuer:    j.issuer,
		Subject:   userID,
		Audience:  jwt.ClaimStrings{Audience},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(AccessTTL)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(j.secret)
}

// Verify checks the signature, algorithm, issuer, audience and expiry of raw and returns its user ID.
func (j *JWT) Verify(_ context.Context, raw string) (string, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return j.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(j.issuer),
		jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(j.now),
	)
	if err != nil {
		return "", err
	}
	if claims.Subject == "" {
		return "", errNoSubject
	}
	return claims.Subject, nil
}
