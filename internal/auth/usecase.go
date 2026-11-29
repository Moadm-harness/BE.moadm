package auth

import (
	"context"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/mailer"
)

// Service runs the magic link login and the refresh token rotation.
type Service struct {
	db          *db.DB
	mailer      mailer.Mailer
	tokens      *TokenIssuer
	frontendURL string
	now         func() time.Time
}

// NewService returns a Service. frontendURL is the mail link base without the trailing slash.
func NewService(d *db.DB, m mailer.Mailer, tokens *TokenIssuer, frontendURL string, now func() time.Time) *Service {
	return nil
}

// RequestMagicLink stores a new magic link token and mails the link to email.
func (s *Service) RequestMagicLink(ctx context.Context, email string) error {
	return nil
}

// VerifyMagicLink consumes the magic link token, creates the user if needed, and issues tokens.
func (s *Service) VerifyMagicLink(ctx context.Context, token string) (TokenPair, User, error) {
	return TokenPair{}, User{}, nil
}

// Refresh revokes refreshToken and issues a new token pair.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	return TokenPair{}, nil
}

// Logout revokes refreshToken when it is still valid.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	return nil
}
