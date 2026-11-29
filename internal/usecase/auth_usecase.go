package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

// AccessToken is a signed JWT and how long it stays valid.
type AccessToken struct {
	Token     string
	ExpiresIn time.Duration
}

// AuthUsecase signs accounts up, logs them in, and checks access tokens.
type AuthUsecase struct {
	accounts AccountRepository
	hasher   *hash.Hasher
	tokens   *token.JWT
	clock    clock.Clock
	rand     io.Reader
}

// NewAuthUsecase returns an AuthUsecase.
func NewAuthUsecase(accounts AccountRepository, hasher *hash.Hasher, tokens *token.JWT, c clock.Clock, rand io.Reader) *AuthUsecase {
	return &AuthUsecase{accounts: accounts, hasher: hasher, tokens: tokens, clock: c, rand: rand}
}

// Signup creates an account that stores only the bcrypt hash of password.
func (u *AuthUsecase) Signup(ctx context.Context, email account.Email, password account.Password) (account.Account, error) {
	hashed, err := u.hasher.Hash(ctx, password.String())
	if err != nil {
		return account.Account{}, waitError(err)
	}
	id, err := token.NewUUID(u.rand)
	if err != nil {
		return account.Account{}, fmt.Errorf("계정 ID 생성 실패: %w", err)
	}
	a := account.Account{ID: id, Email: email.String(), PasswordHash: hashed, CreatedAt: u.clock.Now()}
	if err := u.accounts.Create(ctx, a); err != nil {
		return account.Account{}, fmt.Errorf("create account: %w", err)
	}
	return a, nil
}

// Login checks the credentials and issues an access token. Every failure gives ErrInvalidCredentials.
// Why: it takes raw strings so a malformed email or password still pays for a dummy hash compare and gets the same 401.
func (u *AuthUsecase) Login(ctx context.Context, rawEmail, rawPassword string) (AccessToken, error) {
	email, emailErr := account.NewEmail(rawEmail)
	password, passwordErr := account.NewPassword(rawPassword)
	if emailErr != nil || passwordErr != nil {
		return AccessToken{}, u.reject(ctx)
	}
	a, err := u.accounts.FindByEmail(ctx, email.String())
	if errors.Is(err, account.ErrNotFound) {
		return AccessToken{}, u.reject(ctx)
	}
	if err != nil {
		return AccessToken{}, fmt.Errorf("find account: %w", err)
	}
	ok, err := u.hasher.Compare(ctx, a.PasswordHash, password.String())
	if err != nil {
		return AccessToken{}, waitError(err)
	}
	if !ok {
		return AccessToken{}, ErrInvalidCredentials
	}
	signed, err := u.tokens.Issue(a.ID, u.clock.Now())
	if err != nil {
		return AccessToken{}, fmt.Errorf("토큰 발급 실패: %w", err)
	}
	return AccessToken{Token: signed, ExpiresIn: u.tokens.TTL()}, nil
}

// Authenticate verifies an access token and returns the account ID it was issued to.
func (u *AuthUsecase) Authenticate(ctx context.Context, raw string) (string, error) {
	id, err := u.tokens.Verify(raw, u.clock.Now())
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}
	exists, err := u.accounts.Exists(ctx, id)
	if err != nil {
		return "", fmt.Errorf("check token account: %w", err)
	}
	if !exists {
		return "", ErrUnauthorized
	}
	return id, nil
}

// IsAdmin reports whether the account is an operator. It reads accounts.is_admin on every call.
func (u *AuthUsecase) IsAdmin(ctx context.Context, accountID string) (bool, error) {
	admin, err := u.accounts.IsAdmin(ctx, accountID)
	if err != nil {
		return false, fmt.Errorf("check operator: %w", err)
	}
	return admin, nil
}

func (u *AuthUsecase) reject(ctx context.Context) error {
	if err := u.hasher.CompareDummy(ctx); err != nil {
		return waitError(err)
	}
	return ErrInvalidCredentials
}
