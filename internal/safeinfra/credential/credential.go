package credential

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

const (
	maxAccessKeyIDLength = 128
	maxSecretLength      = 256
	validateTimeout      = 30 * time.Second
)

var aliasPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

var (
	ErrUnsupportedProvider = errors.New("credential: unsupported provider")
	ErrAliasConflict       = errors.New("credential: alias already exists")
	ErrNotFound            = errors.New("credential: not found")
)

// ArgumentError is an invalid request field.
type ArgumentError struct {
	Message string
}

func (e *ArgumentError) Error() string { return "credential: " + e.Message }

// ValidationError means the provider rejected the key (Invalid) or could not be reached.
type ValidationError struct {
	Invalid bool
	Message string
}

func (e *ValidationError) Error() string { return "credential: " + e.Message }

// Credential is a stored key without its secret.
type Credential struct {
	ID          string
	UserID      string
	Provider    string
	Alias       string
	AccessKeyID string
	AccountID   string
	CreatedAt   time.Time
}

// Secret is the encrypted part of a stored key.
type Secret struct {
	UserID      string
	AccessKeyID string
	Ciphertext  []byte
}

// Repository stores credentials. Every method except Secret is scoped to one user.
type Repository interface {
	AliasExists(ctx context.Context, userID, alias string) (bool, error)
	Insert(ctx context.Context, c Credential, ciphertext []byte) error
	List(ctx context.Context, userID string) ([]Credential, error)
	Delete(ctx context.Context, userID, id string) error
	FindByAlias(ctx context.Context, userID, alias string) (cloud.Ref, error)
	Secret(ctx context.Context, id string) (Secret, error)
}

// RegisterInput is a key registration request.
type RegisterInput struct {
	Provider        string
	Alias           string
	AccessKeyID     string
	SecretAccessKey string
}

// Service registers, lists and deletes keys, and is the only place that decrypts them.
type Service struct {
	repo      Repository
	cipher    *Cipher
	providers map[string]cloud.Provider
	now       func() time.Time
	log       *slog.Logger
}

// NewService returns a Service.
func NewService(repo Repository, c *Cipher, providers map[string]cloud.Provider, now func() time.Time, log *slog.Logger) *Service {
	return &Service{repo: repo, cipher: c, providers: providers, now: now, log: log}
}

// Register checks the fields, then the alias, then the key with the provider, and stores the key.
func (s *Service) Register(ctx context.Context, userID string, in RegisterInput) (Credential, error) {
	provider, ok := s.providers[in.Provider]
	if !ok {
		return Credential{}, ErrUnsupportedProvider
	}
	keyID := strings.TrimSpace(in.AccessKeyID)
	switch {
	case !aliasPattern.MatchString(in.Alias):
		return Credential{}, &ArgumentError{Message: "alias must be 1 to 32 characters of a-z, 0-9 and -"}
	case keyID == "" || len(keyID) > maxAccessKeyIDLength:
		return Credential{}, &ArgumentError{Message: "access_key_id is required"}
	case strings.TrimSpace(in.SecretAccessKey) == "" || len(in.SecretAccessKey) > maxSecretLength:
		return Credential{}, &ArgumentError{Message: "secret_access_key is required"}
	}
	exists, err := s.repo.AliasExists(ctx, userID, in.Alias)
	if err != nil {
		return Credential{}, err
	}
	if exists {
		return Credential{}, ErrAliasConflict
	}

	vctx, cancel := context.WithTimeout(ctx, validateTimeout)
	defer cancel()
	accountID, err := provider.ValidateCredential(vctx, cloud.Credentials{AccessKeyID: keyID, SecretAccessKey: in.SecretAccessKey})
	if err != nil {
		var cerr *cloud.Error
		if errors.As(err, &cerr) && cerr.Code == cloud.CodeAuthFailed {
			return Credential{}, &ValidationError{Invalid: true, Message: cerr.Message}
		}
		code := cloud.CodeUpstream
		if cerr != nil {
			code = cerr.Code
		}
		s.log.Warn("credential validation failed", "provider", in.Provider, "code", string(code))
		return Credential{}, &ValidationError{Message: "the provider could not validate the key; try again later"}
	}

	c := Credential{
		ID:          token.NewID(),
		UserID:      userID,
		Provider:    in.Provider,
		Alias:       in.Alias,
		AccessKeyID: keyID,
		AccountID:   accountID,
		CreatedAt:   s.now(),
	}
	sealed := s.cipher.Seal([]byte(in.SecretAccessKey), additionalData(userID, c.ID))
	if err := s.repo.Insert(ctx, c, sealed); err != nil {
		return Credential{}, err
	}
	return c, nil
}

// List returns the user's keys.
func (s *Service) List(ctx context.Context, userID string) ([]Credential, error) {
	return s.repo.List(ctx, userID)
}

// Delete deletes the user's key. Another user's key is reported as ErrNotFound.
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	return s.repo.Delete(ctx, userID, id)
}

// Lookup finds the user's key by alias without decrypting it.
func (s *Service) Lookup(ctx context.Context, userID, alias string) (cloud.Ref, error) {
	ref, err := s.repo.FindByAlias(ctx, userID, alias)
	if errors.Is(err, ErrNotFound) {
		return cloud.Ref{}, cloud.ErrCredentialNotFound
	}
	return ref, err
}

// Decrypt returns the key found by Lookup. A key deleted in between is reported as cloud.ErrCredentialNotFound.
func (s *Service) Decrypt(ctx context.Context, ref cloud.Ref) (cloud.Credentials, error) {
	sec, err := s.repo.Secret(ctx, ref.ID)
	if errors.Is(err, ErrNotFound) {
		return cloud.Credentials{}, cloud.ErrCredentialNotFound
	}
	if err != nil {
		return cloud.Credentials{}, err
	}
	plain, err := s.cipher.Open(sec.Ciphertext, additionalData(sec.UserID, ref.ID))
	if err != nil {
		s.log.Error("credential cannot be decrypted", "credential_id", ref.ID)
		return cloud.Credentials{}, cloud.ErrCredentialUnreadable
	}
	return cloud.Credentials{AccessKeyID: sec.AccessKeyID, SecretAccessKey: string(plain)}, nil
}

// MaskKeyID shows only the last 4 characters of an access key id.
func MaskKeyID(keyID string) string {
	if len(keyID) <= 4 {
		return "****"
	}
	return "****" + keyID[len(keyID)-4:]
}
