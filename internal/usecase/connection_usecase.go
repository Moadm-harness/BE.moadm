package usecase

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

// IssuedKey is a raw account key given to its owner.
type IssuedKey struct {
	Raw       string
	Prefix    string
	CreatedAt time.Time
}

// KeyStatus tells whether an account has a key, without the raw key.
type KeyStatus struct {
	Exists    bool
	Prefix    string
	CreatedAt time.Time
}

// Manifest is a kit as an AI tool reads it, resolved through the current catalog.
type Manifest struct {
	Kit             kit.Kit
	Fragments       []survey.ResolvedFragment
	Plugins         []survey.ResolvedPlugin
	InstallCommands []string
	Warnings        []string
}

// ConnectionUsecase manages account keys and serves kits to AI tools that hold a key.
type ConnectionUsecase struct {
	kits   KitRepository
	keys   AccountKeyRepository
	survey *survey.Survey
	cipher *token.KeyCipher
	clock  clock.Clock
	rand   io.Reader
}

// NewConnectionUsecase returns a ConnectionUsecase.
func NewConnectionUsecase(kits KitRepository, keys AccountKeyRepository, s *survey.Survey, cipher *token.KeyCipher, c clock.Clock, rand io.Reader) *ConnectionUsecase {
	return &ConnectionUsecase{kits: kits, keys: keys, survey: s, cipher: cipher, clock: c, rand: rand}
}

// Connect returns the account key for a kit the account owns, creating the key on first use.
func (u *ConnectionUsecase) Connect(ctx context.Context, accountID, kitID string) (IssuedKey, error) {
	if _, err := u.kits.FindByIDAndAccount(ctx, kitID, accountID); err != nil {
		return IssuedKey{}, fmt.Errorf("연결용 kit 조회 실패: %w", err)
	}
	candidate, _, err := u.newKey(accountID)
	if err != nil {
		return IssuedKey{}, fmt.Errorf("계정의 키 생성 실패: %w", err)
	}
	stored, err := u.keys.GetOrCreate(ctx, candidate)
	if err != nil {
		return IssuedKey{}, fmt.Errorf("계정의 키 조회·생성 실패: %w", err)
	}
	raw, err := u.open(accountID, stored)
	if err != nil {
		return IssuedKey{}, fmt.Errorf("계정의 키 복호화 실패: %w", err)
	}
	return IssuedKey{Raw: raw, Prefix: stored.Prefix, CreatedAt: stored.CreatedAt}, nil
}

// Rotate replaces the account key. The previous key stops working at once.
func (u *ConnectionUsecase) Rotate(ctx context.Context, accountID string) (IssuedKey, error) {
	k, raw, err := u.newKey(accountID)
	if err != nil {
		return IssuedKey{}, fmt.Errorf("계정의 키 생성 실패: %w", err)
	}
	if err := u.keys.Replace(ctx, k); err != nil {
		return IssuedKey{}, fmt.Errorf("계정의 키 교체 실패: %w", err)
	}
	return IssuedKey{Raw: raw, Prefix: k.Prefix, CreatedAt: k.CreatedAt}, nil
}

// Revoke deletes the account key if there is one.
func (u *ConnectionUsecase) Revoke(ctx context.Context, accountID string) error {
	if err := u.keys.Delete(ctx, accountID); err != nil {
		return fmt.Errorf("계정의 키 폐기 실패: %w", err)
	}
	return nil
}

// Status reports whether the account has a key.
func (u *ConnectionUsecase) Status(ctx context.Context, accountID string) (KeyStatus, error) {
	k, err := u.keys.FindByAccount(ctx, accountID)
	if errors.Is(err, account.ErrKeyNotFound) {
		return KeyStatus{}, nil
	}
	if err != nil {
		return KeyStatus{}, fmt.Errorf("계정의 키 상태 조회 실패: %w", err)
	}
	return KeyStatus{Exists: true, Prefix: k.Prefix, CreatedAt: k.CreatedAt}, nil
}

// AuthenticateKey returns the account that owns raw.
func (u *ConnectionUsecase) AuthenticateKey(ctx context.Context, raw string) (string, error) {
	if !token.LooksLikeAccountKey(raw) {
		return "", ErrInvalidAccountKey
	}
	id, err := u.keys.FindAccountIDByHash(ctx, token.HashAccountKey(raw))
	if errors.Is(err, account.ErrKeyNotFound) {
		return "", ErrInvalidAccountKey
	}
	if err != nil {
		return "", fmt.Errorf("계정의 키 인증 실패: %w", err)
	}
	return id, nil
}

// Remote returns the kit manifest. Fragment and plugin content comes from the current catalog; rules and tag matching are not run again.
func (u *ConnectionUsecase) Remote(ctx context.Context, accountID, kitID string) (Manifest, error) {
	k, err := u.kits.FindByIDAndAccount(ctx, kitID, accountID)
	if err != nil {
		return Manifest{}, fmt.Errorf("원격 조회용 kit 조회 실패: %w", err)
	}
	ids := make([]string, 0, len(k.Composition.Fragments))
	for _, f := range k.Composition.Fragments {
		ids = append(ids, f.ID)
	}
	res := u.survey.Resolve(k.Composition.Tool, k.Composition.SurveyVersion, ids)
	pluginIDs := make([]string, 0, len(k.Composition.Plugins))
	for _, p := range k.Composition.Plugins {
		pluginIDs = append(pluginIDs, p.ID)
	}
	plugins := u.survey.ResolvePlugins(k.Composition.Tool, pluginIDs)
	warnings := append(append(append([]string{}, k.Composition.Warnings...), res.Warnings...), plugins.Warnings...)
	return Manifest{Kit: k, Fragments: res.Fragments, Plugins: plugins.Plugins, InstallCommands: plugins.InstallCommands, Warnings: warnings}, nil
}

func (u *ConnectionUsecase) newKey(accountID string) (account.Key, string, error) {
	raw, err := token.NewAccountKey(u.rand)
	if err != nil {
		return account.Key{}, "", err
	}
	ciphertext, err := u.cipher.Encrypt(u.rand, []byte(raw), []byte(accountID))
	if err != nil {
		return account.Key{}, "", fmt.Errorf("계정의 키 암호화 실패: %w", err)
	}
	k := account.Key{
		AccountID:  accountID,
		Hash:       token.HashAccountKey(raw),
		Ciphertext: ciphertext,
		Prefix:     token.AccountKeyPrefixOf(raw),
		CreatedAt:  u.clock.Now(),
	}
	return k, raw, nil
}

func (u *ConnectionUsecase) open(accountID string, k account.Key) (string, error) {
	plain, err := u.cipher.Decrypt(k.Ciphertext, []byte(accountID))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrKeyDecrypt, err)
	}
	raw := string(plain)
	if subtle.ConstantTimeCompare([]byte(token.HashAccountKey(raw)), []byte(k.Hash)) != 1 {
		return "", fmt.Errorf("%w: 키가 저장된 해시와 다릅니다", ErrKeyDecrypt)
	}
	return raw, nil
}
