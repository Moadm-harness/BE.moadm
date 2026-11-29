package token

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// AccountKeyPrefix starts every account key so it is never mistaken for a JWT.
const AccountKeyPrefix = "mk_"

const (
	accountKeyBytes = 32
	keyPrefixLength = 8
	keyInfo         = "moadm/account-key/v1"
	aesKeyBytes     = 32
)

// ErrDecrypt means a stored account key could not be decrypted.
var ErrDecrypt = errors.New("account key decryption failed")

// NewAccountKey returns mk_ followed by 32 random bytes in base64url.
func NewAccountKey(r io.Reader) (string, error) {
	b := make([]byte, accountKeyBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("read account key bytes: %w", err)
	}
	return AccountKeyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// LooksLikeAccountKey reports whether raw has the account key prefix.
func LooksLikeAccountKey(raw string) bool {
	return strings.HasPrefix(raw, AccountKeyPrefix) && len(raw) > len(AccountKeyPrefix)
}

// HashAccountKey returns the hex SHA-256 used to look a key up.
func HashAccountKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// AccountKeyPrefixOf returns the first characters shown to users to tell keys apart.
func AccountKeyPrefixOf(raw string) string {
	if len(raw) < keyPrefixLength {
		return raw
	}
	return raw[:keyPrefixLength]
}

// KeyCipher encrypts account keys with AES-256-GCM.
type KeyCipher struct {
	aead cipher.AEAD
}

// NewKeyCipher derives the AES key from secret with HKDF-SHA256.
func NewKeyCipher(secret string) (*KeyCipher, error) {
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, keyInfo, aesKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("derive key encryption key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &KeyCipher{aead: aead}, nil
}

// Encrypt returns nonce||ciphertext. aad binds the ciphertext to its owner.
func (c *KeyCipher) Encrypt(r io.Reader, plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize(), c.aead.NonceSize()+len(plaintext)+c.aead.Overhead())
	if _, err := io.ReadFull(r, nonce); err != nil {
		return nil, fmt.Errorf("read nonce: %w", err)
	}
	return c.aead.Seal(nonce, nonce, plaintext, aad), nil
}

// Decrypt opens data made by Encrypt with the same aad.
func (c *KeyCipher) Decrypt(data, aad []byte) ([]byte, error) {
	n := c.aead.NonceSize()
	if len(data) < n+c.aead.Overhead() {
		return nil, fmt.Errorf("%w: ciphertext too short", ErrDecrypt)
	}
	plain, err := c.aead.Open(nil, data[:n], data[n:], aad)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDecrypt, err)
	}
	return plain, nil
}
