package usecase_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

type noAccounts struct{}

func (noAccounts) Create(context.Context, account.Account) error { return nil }
func (noAccounts) FindByEmail(context.Context, string) (account.Account, error) {
	return account.Account{}, account.ErrNotFound
}
func (noAccounts) Exists(context.Context, string) (bool, error)  { return false, nil }
func (noAccounts) IsAdmin(context.Context, string) (bool, error) { return false, nil }

type noVerifier struct{}

func (noVerifier) Deliver(context.Context, account.Account) bool { return false }

func busyLogin(t *testing.T, wait time.Duration) *usecase.AuthUsecase {
	t.Helper()
	limiter := hash.NewLimiter(1)
	hasher, err := hash.NewHasher(bcrypt.MinCost, limiter, wait)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	if err := limiter.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return usecase.NewAuthUsecase(noAccounts{}, hasher, token.NewJWT("secret-0123456789abcdef-0123456789abcd"), clock.System{}, rand.Reader, noVerifier{})
}

func TestSR07_Login_CanceledContextIsNotServiceBusy(t *testing.T) {
	u := busyLogin(t, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := u.Login(ctx, "nobody@example.com", "password-1234")
	if err == nil {
		t.Fatal("Login succeeded while the context was canceled")
	}
	if errors.Is(err, usecase.ErrServiceBusy) {
		t.Errorf("canceled context mapped to ErrServiceBusy: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v does not wrap context.Canceled", err)
	}
}

func TestSR07_Login_WaitDeadlineIsServiceBusy(t *testing.T) {
	u := busyLogin(t, 20*time.Millisecond)
	_, err := u.Login(context.Background(), "nobody@example.com", "password-1234")
	if !errors.Is(err, usecase.ErrServiceBusy) {
		t.Errorf("Login after the wait limit = %v, want ErrServiceBusy", err)
	}
}
