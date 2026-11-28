package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

const KeyPrefix = "mk_"

const (
	keyRandomBytes  = 32
	displayPrefixLn = 8
)

var keyPattern = regexp.MustCompile(`^mk_[A-Za-z0-9_-]{43}$`)

// Generate returns a new plaintext key: "mk_" followed by 32 random bytes in unpadded base64url.
func Generate() (string, error) {
	b := make([]byte, keyRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate api key: %w", err)
	}
	return KeyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// Hash returns the hex sha256 of key, the only form stored in the database.
func Hash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// Prefix returns the first 8 characters of key for display in key listings.
func Prefix(key string) string {
	if len(key) <= displayPrefixLn {
		return key
	}
	return key[:displayPrefixLn]
}

// ValidKey reports whether key has the generated key format.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// ParseBearer extracts a well-formed key from exactly one Authorization header with a case-insensitive Bearer scheme.
func ParseBearer(h http.Header) (string, bool) {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, token, found := strings.Cut(strings.TrimSpace(values[0]), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if !ValidKey(token) {
		return "", false
	}
	return token, true
}
