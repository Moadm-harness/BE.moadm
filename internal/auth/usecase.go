package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/mailer"
)

const (
	magicLinkTTL      = 15 * time.Minute
	magicLinkInterval = 60 * time.Second
	refreshTokenTTL   = 30 * 24 * time.Hour
	maxEmailBytes     = 254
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
	return &Service{db: d, mailer: m, tokens: tokens, frontendURL: frontendURL, now: now}
}

// RequestMagicLink stores a new magic link token and mails the link to email.
func (s *Service) RequestMagicLink(ctx context.Context, email string) error {
	normalized, ok := normalizeEmail(email)
	if !ok {
		return ErrInvalidEmail
	}
	token, err := newSecretToken()
	if err != nil {
		return err
	}
	now := s.now().UTC()

	var tokenID int64
	err = s.db.InTx(ctx, func(q db.DBTX) error {
		recent, err := hasRecentMagicLink(ctx, q, normalized, now.Add(-magicLinkInterval))
		if err != nil {
			return err
		}
		if recent {
			return ErrTooManyRequests
		}
		tokenID, err = insertMagicLink(ctx, q, normalized, hashToken(token), now.Add(magicLinkTTL), now)
		return err
	})
	if err != nil {
		return err
	}

	link := s.frontendURL + "/auth/verify?token=" + url.QueryEscape(token)
	if err := s.mailer.SendMagicLink(ctx, normalized, link); err != nil {
		// Why: deleting the row both invalidates the unsent link and keeps the 60-second limit from blocking a retry.
		if delErr := deleteMagicLink(context.WithoutCancel(ctx), s.db, tokenID); delErr != nil {
			slog.ErrorContext(ctx, "delete magic link token after mail failure", "token_id", tokenID, "err", delErr)
		}
		return fmt.Errorf("%w: %w", ErrMailSendFailed, err)
	}
	return nil
}

// VerifyMagicLink consumes the magic link token, creates the user if needed, and issues tokens.
func (s *Service) VerifyMagicLink(ctx context.Context, token string) (TokenPair, User, error) {
	if token == "" {
		return TokenPair{}, User{}, ErrInvalidMagicLink
	}
	newID, err := newUserID()
	if err != nil {
		return TokenPair{}, User{}, err
	}
	refresh, err := newSecretToken()
	if err != nil {
		return TokenPair{}, User{}, err
	}
	now := s.now().UTC()

	var user User
	err = s.db.InTx(ctx, func(q db.DBTX) error {
		email, err := consumeMagicLink(ctx, q, hashToken(token), now)
		if err != nil {
			return err
		}
		user, err = ensureUser(ctx, q, newID, email, now)
		if err != nil {
			return err
		}
		return insertRefreshToken(ctx, q, user.ID, hashToken(refresh), now.Add(refreshTokenTTL), now)
	})
	if err != nil {
		return TokenPair{}, User{}, err
	}
	pair, err := s.tokenPair(user.ID, refresh)
	if err != nil {
		return TokenPair{}, User{}, err
	}
	return pair, user, nil
}

// Refresh revokes refreshToken and issues a new token pair.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	if refreshToken == "" {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	next, err := newSecretToken()
	if err != nil {
		return TokenPair{}, err
	}
	now := s.now().UTC()

	var userID string
	err = s.db.InTx(ctx, func(q db.DBTX) error {
		var err error
		userID, err = revokeRefreshToken(ctx, q, hashToken(refreshToken), now)
		if err != nil {
			return err
		}
		return insertRefreshToken(ctx, q, userID, hashToken(next), now.Add(refreshTokenTTL), now)
	})
	if err != nil {
		return TokenPair{}, err
	}
	return s.tokenPair(userID, next)
}

// Logout revokes refreshToken when it is still valid.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	_, err := revokeRefreshToken(ctx, s.db, hashToken(refreshToken), s.now().UTC())
	if errors.Is(err, ErrInvalidRefreshToken) {
		return nil
	}
	return err
}

func (s *Service) tokenPair(userID, refresh string) (TokenPair, error) {
	access, err := s.tokens.Issue(userID)
	if err != nil {
		return TokenPair{}, fmt.Errorf("sign access token: %w", err)
	}
	return TokenPair{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(accessTokenTTL / time.Second)}, nil
}

func normalizeEmail(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Name != "" || addr.Address != trimmed || len(trimmed) > maxEmailBytes {
		return "", false
	}
	return strings.ToLower(trimmed), true
}
