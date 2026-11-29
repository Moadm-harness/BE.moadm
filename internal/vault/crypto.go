package vault

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"filippo.io/age"
	"filippo.io/age/armor"
)

const (
	maxScryptLogN   = 18
	macKeyBytes     = 32
	maxPlainBytes   = 64 << 10
	macPrefix       = "moadm-vault/v1/"
	purposeRemote   = "secret-remote-allowed"
	purposeAccount  = "account"
	accountItemName = "@account"
)

type keys struct {
	identity  *age.X25519Identity
	macKey    []byte
	recipient string
}

type identityPayload struct {
	Identity string `json:"identity"`
	MACKey   []byte `json:"macKey"`
}

type sealedPayload struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func newKeys() (*keys, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return nil, fmt.Errorf("키 만들기 실패: %w", err)
	}
	macKey := make([]byte, macKeyBytes)
	if _, err := rand.Read(macKey); err != nil {
		return nil, fmt.Errorf("MAC 키 만들기 실패: %w", err)
	}
	return &keys{identity: id, macKey: macKey, recipient: id.Recipient().String()}, nil
}

func wrapKeys(k *keys, pw string, logN int) (string, error) {
	r, err := age.NewScryptRecipient(pw)
	if err != nil {
		return "", ErrWeakPassword
	}
	r.SetWorkFactor(logN)
	plain, err := json.Marshal(identityPayload{Identity: k.identity.String(), MACKey: k.macKey})
	if err != nil {
		return "", fmt.Errorf("키 감싸기 실패: %w", err)
	}
	return encryptArmored(plain, r)
}

func unwrapKeys(wrapped, recipient, pw string) (*keys, error) {
	id, err := age.NewScryptIdentity(pw)
	if err != nil {
		return nil, ErrWrongPassword
	}
	id.SetMaxWorkFactor(maxScryptLogN)
	plain, err := decryptArmored(wrapped, id)
	var noMatch *age.NoIdentityMatchError
	if errors.As(err, &noMatch) {
		return nil, ErrWrongPassword
	}
	if err != nil {
		return nil, err
	}
	var p identityPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return nil, fmt.Errorf("감싼 키 해석 실패: %w", ErrCorrupt)
	}
	x, err := age.ParseX25519Identity(p.Identity)
	if err != nil || len(p.MACKey) != macKeyBytes {
		return nil, fmt.Errorf("감싼 키 손상: %w", ErrCorrupt)
	}
	// Why: a replaced recipient would let anyone who holds its identity read every value stored afterwards.
	if x.Recipient().String() != recipient {
		return nil, fmt.Errorf("공개 키가 비밀 키와 맞지 않음: %w", ErrCorrupt)
	}
	return &keys{identity: x, macKey: p.MACKey, recipient: recipient}, nil
}

func seal(recipient, name, value string) (string, error) {
	r, err := age.ParseX25519Recipient(recipient)
	if err != nil {
		return "", fmt.Errorf("공개 키 해석 실패: %w", ErrCorrupt)
	}
	plain, err := json.Marshal(sealedPayload{Name: name, Value: value})
	if err != nil {
		return "", fmt.Errorf("값 암호화 실패: %w", err)
	}
	return encryptArmored(plain, r)
}

// Why: the plaintext carries the name, so a ciphertext copied from another entry is rejected instead of revealed.
func open(k *keys, name, ciphertext string) (string, error) {
	plain, err := decryptArmored(ciphertext, k.identity)
	if err != nil {
		return "", fmt.Errorf("값 복호화 실패: %w", ErrCorrupt)
	}
	var p sealedPayload
	if err := json.Unmarshal(plain, &p); err != nil || p.Name != name {
		return "", fmt.Errorf("값의 이름이 항목과 다름: %w", ErrCorrupt)
	}
	return p.Value, nil
}

func encryptArmored(plain []byte, r age.Recipient) (string, error) {
	var buf bytes.Buffer
	aw := armor.NewWriter(&buf)
	w, err := age.Encrypt(aw, r)
	if err != nil {
		return "", fmt.Errorf("암호화 실패: %w", err)
	}
	if _, err := w.Write(plain); err != nil {
		return "", fmt.Errorf("암호화 실패: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("암호화 실패: %w", err)
	}
	if err := aw.Close(); err != nil {
		return "", fmt.Errorf("암호화 실패: %w", err)
	}
	return buf.String(), nil
}

func decryptArmored(armored string, id age.Identity) ([]byte, error) {
	r, err := age.Decrypt(armor.NewReader(strings.NewReader(armored)), id)
	var noMatch *age.NoIdentityMatchError
	if errors.As(err, &noMatch) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("복호화 실패: %w", ErrCorrupt)
	}
	plain, err := io.ReadAll(io.LimitReader(r, maxPlainBytes+1))
	if err != nil || len(plain) > maxPlainBytes {
		return nil, fmt.Errorf("복호화 실패: %w", ErrCorrupt)
	}
	return plain, nil
}

func ciphertextHash(ciphertext string) [32]byte { return sha256.Sum256([]byte(ciphertext)) }

func computeMAC(key []byte, purpose, name, ciphertext, recipient, serverURL string) string {
	n := len(name)
	if n < 0 || n > math.MaxUint16 {
		return ""
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(macPrefix + purpose))
	m.Write(binary.BigEndian.AppendUint16(nil, uint16(n)))
	m.Write([]byte(name))
	h := ciphertextHash(ciphertext)
	m.Write(h[:])
	m.Write([]byte(recipient))
	m.Write([]byte(serverURL))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func verifyMAC(key []byte, mac, purpose, name, ciphertext, recipient, serverURL string) bool {
	if len(key) != macKeyBytes || mac == "" {
		return false
	}
	want := computeMAC(key, purpose, name, ciphertext, recipient, serverURL)
	return want != "" && hmac.Equal([]byte(want), []byte(mac))
}

func remoteMAC(k *keys, name string, e *secretEntry) string {
	return computeMAC(k.macKey, purposeRemote, name, e.Ciphertext, k.recipient, "")
}

func accountMAC(k *keys, a *accountEntry) string {
	return computeMAC(k.macKey, purposeAccount, accountItemName, a.Ciphertext, k.recipient, a.ServerURL)
}
