package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/mail"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

const (
	verificationTTL = 24 * time.Hour
	// Why: stops one inbox from being flooded through the public resend endpoint.
	verificationCooldown = 60 * time.Second
)

// EmailVerificationUsecase sends verification mail and checks the token in its link.
type EmailVerificationUsecase struct {
	accounts      AccountRepository
	verifications VerificationRepository
	mailer        mail.Sender
	feBaseURL     string
	clock         clock.Clock
	rand          io.Reader
	log           *slog.Logger
}

// NewEmailVerificationUsecase returns an EmailVerificationUsecase. feBaseURL has no trailing slash.
func NewEmailVerificationUsecase(accounts AccountRepository, verifications VerificationRepository, mailer mail.Sender, feBaseURL string, c clock.Clock, rand io.Reader, log *slog.Logger) *EmailVerificationUsecase {
	return &EmailVerificationUsecase{accounts: accounts, verifications: verifications, mailer: mailer, feBaseURL: feBaseURL, clock: c, rand: rand, log: log}
}

// Deliver issues a fresh token and mails its link. It reports whether the mail was sent.
// Why: a failure is logged and not returned, so signup and resend answer the same way whether or not the mail provider is up.
func (u *EmailVerificationUsecase) Deliver(ctx context.Context, a account.Account) bool {
	// Why: a client that hangs up after signup must not cancel the mail, or the account is left without a link.
	if err := u.send(context.WithoutCancel(ctx), a); err != nil {
		u.log.Error("send verification mail", "accountId", a.ID, "error", err)
		return false
	}
	return true
}

func (u *EmailVerificationUsecase) send(ctx context.Context, a account.Account) error {
	raw, err := token.NewOpaqueToken(u.rand)
	if err != nil {
		return fmt.Errorf("인증 토큰 생성 실패: %w", err)
	}
	now := u.clock.Now()
	hashed := token.HashOpaqueToken(raw)
	if err := u.verifications.Add(ctx, a.ID, hashed, now, now.Add(verificationTTL)); err != nil {
		return fmt.Errorf("인증 토큰 저장 실패: %w", err)
	}
	link := u.feBaseURL + "/verify-email?token=" + url.QueryEscape(raw)
	body := "Moadm 가입을 마치려면 아래 링크를 여십시오. 링크는 24시간 동안 유효합니다.\n\n" +
		link + "\n\n가입하지 않았다면 이 메일을 무시하십시오.\n"
	if err := u.mailer.Send(ctx, mail.Message{To: a.Email, Subject: "[Moadm] 이메일 인증", Body: body}); err != nil {
		// Why: the new link never reached the user, so drop it and keep the older link working.
		if rmErr := u.verifications.Remove(ctx, hashed); rmErr != nil {
			u.log.Error("remove unsent verification token", "accountId", a.ID, "error", rmErr)
		}
		return fmt.Errorf("인증 메일 발송 실패: %w", err)
	}
	// Why: only now may the older links stop working, because the new mail was sent.
	if err := u.verifications.RemoveOthers(ctx, a.ID, hashed); err != nil {
		u.log.Error("remove older verification tokens", "accountId", a.ID, "error", err)
	}
	return nil
}

// Verify marks the token's account verified. A bad token gives account.ErrInvalidVerificationToken.
func (u *EmailVerificationUsecase) Verify(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return account.ErrInvalidVerificationToken
	}
	if err := u.verifications.Consume(ctx, token.HashOpaqueToken(rawToken), u.clock.Now()); err != nil {
		if errors.Is(err, account.ErrInvalidVerificationToken) {
			return err
		}
		return fmt.Errorf("이메일 인증 처리 실패: %w", err)
	}
	return nil
}

// Resend mails a new link to an unverified account. It returns nil whether or not it sent anything,
// so the status code of the endpoint never depends on the account. A malformed email gives account.ErrInvalidEmail.
func (u *EmailVerificationUsecase) Resend(ctx context.Context, rawEmail string) error {
	email, err := account.NewEmail(rawEmail)
	if err != nil {
		return err
	}
	a, err := u.accounts.FindByEmail(ctx, email.String())
	if errors.Is(err, account.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("계정 조회 실패: %w", err)
	}
	if a.Verified() {
		return nil
	}
	last, ok, err := u.verifications.LatestCreatedAt(ctx, a.ID)
	if err != nil {
		return fmt.Errorf("인증 토큰 조회 실패: %w", err)
	}
	if ok && u.clock.Now().Sub(last) < verificationCooldown {
		return nil
	}
	u.Deliver(ctx, a)
	return nil
}
