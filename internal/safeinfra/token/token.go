package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// New returns 32 random bytes as unpadded base64url text.
func New() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// NewID returns 16 random bytes as hex text, for row identifiers.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Hash returns the hex SHA-256 of a raw token. Only this value is stored.
func Hash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Outcome is the result of consuming a single-use value. Missing covers absent, expired, revoked and
// other-client values; Revoked means a reuse after the grace period revoked the family.
type Outcome int

const (
	Consumed Outcome = iota
	Missing
	Reused
	Revoked
	Rejected
)
