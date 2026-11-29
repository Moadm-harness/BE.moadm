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

// VerificationSender mails an account its email verification link.
type VerificationSender interface {
	// Deliver reports whether the mail was sent. It never returns an error.
	Deliver(ctx context.Context, a account.Account) bool
}

// AuthUsecase signs accounts up, logs them in, and checks access tokens.
type AuthUsecase struct {
	accounts AccountRepository
	hasher   *hash.Hasher
	tokens   *token.JWT
	clock    clock.Clock
	rand     io.Reader
	verifier VerificationSender
}

// NewAuthUsecase returns an AuthUsecase.
func NewAuthUsecase(accounts AccountRepository, hasher *hash.Hasher, tokens *token.JWT, c clock.Clock, rand io.Reader, verifier VerificationSender) *AuthUsecase {
	return &AuthUsecase{accounts: accounts, hasher: hasher, tokens: tokens, clock: c, rand: rand, verifier: verifier}
}

// SignupResult is a new account and whether its verification mail went out.
type SignupResult struct {
	Account               account.Account
	VerificationEmailSent bool
}

// Signup creates an account that stores only the bcrypt hash of password, then mails the verification link.
// Why: a mail failure does not fail the signup. The email is already taken, so a retry would only give EMAIL_ALREADY_EXISTS.
func (u *AuthUsecase) Signup(ctx context.Context, email account.Email, password account.Password) (SignupResult, error) {
	hashed, err := u.hasher.Hash(ctx, password.String())
	if err != nil {
		return SignupResult{}, waitError(err)
	}
	id, err := token.NewUUID(u.rand)
	if err != nil {
		return SignupResult{}, fmt.Errorf("계정 ID 생성 실패: %w", err)
	}
	a := account.Account{ID: id, Email: email.String(), PasswordHash: hashed, CreatedAt: u.clock.Now()}
	if err := u.accounts.Create(ctx, a); err != nil {
		return SignupResult{}, fmt.Errorf("계정 저장 실패: %w", err)
	}
	return SignupResult{Account: a, VerificationEmailSent: u.verifier.Deliver(ctx, a)}, nil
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
		return AccessToken{}, fmt.Errorf("계정 조회 실패: %w", err)
	}
	ok, err := u.hasher.Compare(ctx, a.PasswordHash, password.String())
	if err != nil {
		return AccessToken{}, waitError(err)
	}
	if !ok {
		return AccessToken{}, ErrInvalidCredentials
	}
	// Why: checked only after the password matched, so someone without the password cannot probe the verification status.
	if !a.Verified() {
		return AccessToken{}, ErrEmailNotVerified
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
		return "", fmt.Errorf("토큰 계정 확인 실패: %w", err)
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
		return false, fmt.Errorf("운영자 확인 실패: %w", err)
	}
	return admin, nil
}

func (u *AuthUsecase) reject(ctx context.Context) error {
	if err := u.hasher.CompareDummy(ctx); err != nil {
		return waitError(err)
	}
	return ErrInvalidCredentials
}
