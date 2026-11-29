package token

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
)

const opaqueTokenBytes = 32

// NewOpaqueToken returns 32 random bytes from r in base64url. It carries no data and is only a lookup secret.
func NewOpaqueToken(r io.Reader) (string, error) {
	b := make([]byte, opaqueTokenBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("read opaque token bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashOpaqueToken returns the hex SHA-256 stored in place of the raw token.
func HashOpaqueToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
