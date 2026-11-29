package credential

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

const cipherVersion byte = 1

var errBadCiphertext = errors.New("credential: ciphertext cannot be opened")

// Cipher encrypts secrets with AES-256-GCM. The format is version(1) | nonce(12) | ciphertext+tag.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher returns a Cipher for a 32-byte master key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("credential: master key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Seal encrypts plaintext bound to aad.
func (c *Cipher) Seal(plaintext []byte, aad string) []byte {
	nonce := make([]byte, c.aead.NonceSize())
	_, _ = rand.Read(nonce)
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+c.aead.Overhead())
	out = append(out, cipherVersion)
	out = append(out, nonce...)
	return c.aead.Seal(out, nonce, plaintext, []byte(aad))
}

// Open decrypts a value from Seal with the same aad.
func (c *Cipher) Open(sealed []byte, aad string) ([]byte, error) {
	n := c.aead.NonceSize()
	if len(sealed) < 1+n+c.aead.Overhead() || sealed[0] != cipherVersion {
		return nil, errBadCiphertext
	}
	plain, err := c.aead.Open(nil, sealed[1:1+n], sealed[1+n:], []byte(aad))
	if err != nil {
		return nil, errBadCiphertext
	}
	return plain, nil
}

// Why: binding the owner and row id means a ciphertext copied to another row or user does not decrypt.
func additionalData(userID, credentialID string) string {
	return "cred:" + userID + ":" + credentialID
}
