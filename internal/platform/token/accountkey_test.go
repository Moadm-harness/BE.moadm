package token_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

const keySecret = "key-secret-abcdef0123456789-abcdef0123"

func TestQR03_AccountKey_Format(t *testing.T) {
	raw, err := token.NewAccountKey(rand.Reader)
	if err != nil {
		t.Fatalf("NewAccountKey: %v", err)
	}
	if !strings.HasPrefix(raw, "mk_") {
		t.Fatalf("key %q does not start with mk_", raw)
	}
	body, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, "mk_"))
	if err != nil || len(body) != 32 {
		t.Errorf("key body decodes to %d bytes (err %v), want 32 bytes of base64url", len(body), err)
	}
	other, _ := token.NewAccountKey(rand.Reader)
	if raw == other {
		t.Error("two generated keys are equal")
	}
	if !token.LooksLikeAccountKey(raw) || token.LooksLikeAccountKey("mk_") || token.LooksLikeAccountKey("eyJhbGciOi") {
		t.Error("LooksLikeAccountKey accepts or rejects the wrong shapes")
	}
}

func TestQR03_AccountKey_ReadErrorIsReturned(t *testing.T) {
	if _, err := token.NewAccountKey(iotest.ErrReader(errors.New("entropy gone"))); err == nil {
		t.Error("NewAccountKey ignored a failing reader")
	}
	if _, err := token.NewAccountKey(bytes.NewReader(make([]byte, 5))); err == nil {
		t.Error("NewAccountKey accepted a short read")
	}
}

func TestQR03_AccountKey_HashAndPrefix(t *testing.T) {
	const raw = "mk_example-key-value"
	sum := sha256.Sum256([]byte(raw))
	if got := token.HashAccountKey(raw); got != hex.EncodeToString(sum[:]) {
		t.Errorf("HashAccountKey = %q, want the hex SHA-256", got)
	}
	if token.HashAccountKey(raw) == token.HashAccountKey(raw+"x") {
		t.Error("different keys share a hash")
	}
	if got := token.AccountKeyPrefixOf(raw); got != "mk_examp" {
		t.Errorf("AccountKeyPrefixOf = %q, want the first 8 characters", got)
	}
	if got := token.AccountKeyPrefixOf("mk_"); got != "mk_" {
		t.Errorf("AccountKeyPrefixOf(short) = %q, want it unchanged", got)
	}
}

func TestQR03_KeyCipher_RoundTripAndBinding(t *testing.T) {
	c, err := token.NewKeyCipher(keySecret)
	if err != nil {
		t.Fatalf("NewKeyCipher: %v", err)
	}
	plain, aad := []byte("mk_secret-key"), []byte(accountID)
	sealed, err := c.Encrypt(rand.Reader, plain, aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Contains(sealed, plain) {
		t.Error("ciphertext contains the plaintext")
	}
	got, err := c.Decrypt(sealed, aad)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Decrypt = %q, %v, want %q", got, err, plain)
	}

	t.Run("aad_mismatch", func(t *testing.T) {
		if _, err := c.Decrypt(sealed, []byte("another-account")); !errors.Is(err, token.ErrDecrypt) {
			t.Errorf("Decrypt with wrong aad = %v, want ErrDecrypt", err)
		}
	})
	t.Run("tampered_ciphertext", func(t *testing.T) {
		tampered := bytes.Clone(sealed)
		tampered[len(tampered)-1] ^= 0xff
		if _, err := c.Decrypt(tampered, aad); !errors.Is(err, token.ErrDecrypt) {
			t.Errorf("Decrypt of tampered data = %v, want ErrDecrypt", err)
		}
	})
	t.Run("too_short", func(t *testing.T) {
		if _, err := c.Decrypt([]byte("short"), aad); !errors.Is(err, token.ErrDecrypt) {
			t.Errorf("Decrypt of short data = %v, want ErrDecrypt", err)
		}
	})
	t.Run("other_secret", func(t *testing.T) {
		other, err := token.NewKeyCipher("different-secret-abcdef0123456789-0123")
		if err != nil {
			t.Fatalf("NewKeyCipher: %v", err)
		}
		if _, err := other.Decrypt(sealed, aad); !errors.Is(err, token.ErrDecrypt) {
			t.Errorf("Decrypt with another secret = %v, want ErrDecrypt", err)
		}
	})
	t.Run("reader_failure", func(t *testing.T) {
		if _, err := c.Encrypt(iotest.ErrReader(errors.New("no entropy")), plain, aad); err == nil {
			t.Error("Encrypt ignored a failing nonce reader")
		}
	})
}

func TestQR03_KeyCipher_NonceDiffersEveryTime(t *testing.T) {
	c, err := token.NewKeyCipher(keySecret)
	if err != nil {
		t.Fatalf("NewKeyCipher: %v", err)
	}
	const nonceSize = 12
	seen := map[string]bool{}
	for range 20 {
		sealed, err := c.Encrypt(rand.Reader, []byte("same plaintext"), []byte(accountID))
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		nonce := string(sealed[:nonceSize])
		if seen[nonce] {
			t.Fatal("a nonce was used twice")
		}
		seen[nonce] = true
	}
}
