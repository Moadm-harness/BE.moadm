package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"time"

	mailer "github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

const (
	LinkTTL      = 15 * time.Minute
	LinkInterval = time.Minute
	AccessTTL    = 15 * time.Minute
	RefreshTTL   = 30 * 24 * time.Hour
	ReuseGrace   = 30 * time.Second

	maxTokenLength = 512
	maxEmailLength = 254
	mailTimeout    = 15 * time.Second
)

var (
	ErrInvalidEmail      = errors.New("auth: invalid email")
	ErrRateLimited       = errors.New("auth: a login link was sent to this email less than a minute ago")
	ErrMailUnavailable   = errors.New("auth: mail could not be sent")
	ErrInvalidLoginToken = errors.New("auth: invalid login token")
	ErrInvalidRefresh    = errors.New("auth: invalid refresh token")
)

// User is an account.
type User struct {
	ID    string
	Email string
}

// NewLoginLink is a login link to store unless the same email got one after RecentSince.
type NewLoginLink struct {
	Email       string
	TokenHash   string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	RecentSince time.Time
}

// LinkIssue consumes a login link, creates the account if needed and stores a new refresh token family.
type LinkIssue struct {
	TokenHash        string
	Now              time.Time
	NewUserID        string
	FamilyID         string
	RefreshHash      string
	RefreshExpiresAt time.Time
}

// RefreshRotation consumes a refresh token and stores its replacement in the same family.
type RefreshRotation struct {
	OldHash      string
	Now          time.Time
	Grace        time.Duration
	NewHash      string
	NewExpiresAt time.Time
}

// RotationResult is the outcome of a refresh rotation.
type RotationResult struct {
	Outcome  token.Outcome
	UserID   string
	FamilyID string
}

// Repository stores login links, users and browser refresh tokens.
type Repository interface {
	CreateLoginLink(ctx context.Context, link NewLoginLink) (id int64, err error)
	DeleteLoginLink(ctx context.Context, id int64) error
	ConsumeLinkAndIssue(ctx context.Context, p LinkIssue) (User, token.Outcome, error)
	RotateRefresh(ctx context.Context, p RefreshRotation) (RotationResult, error)
}

// Session is a browser token pair. User is set only after a login link.
type Session struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	User         *User
}

// Service runs the login link and browser session flows.
type Service struct {
	repo      Repository
	mailer    mailer.Sender
	tokens    *JWT
	feBaseURL string
	now       func() time.Time
	log       *slog.Logger
}

// NewService returns a Service. Login links point to feBaseURL.
func NewService(repo Repository, m mailer.Sender, tokens *JWT, feBaseURL string, now func() time.Time, log *slog.Logger) *Service {
	return &Service{repo: repo, mailer: m, tokens: tokens, feBaseURL: feBaseURL, now: now, log: log}
}

// RequestLink stores a login link for email and mails it.
func (s *Service) RequestLink(ctx context.Context, rawEmail string) error {
	email, ok := normalizeEmail(rawEmail)
	if !ok {
		return ErrInvalidEmail
	}
	now := s.now()
	raw := token.New()
	id, err := s.repo.CreateLoginLink(ctx, NewLoginLink{
		Email:       email,
		TokenHash:   token.Hash(raw),
		CreatedAt:   now,
		ExpiresAt:   now.Add(LinkTTL),
		RecentSince: now.Add(-LinkInterval),
	})
	if err != nil {
		return err
	}
	// Why: the send and the cleanup must finish even if the client disconnects, so the row matches the outcome.
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTimeout)
	defer cancel()
	if err := s.mailer.Send(sendCtx, loginMail(email, s.linkURL(raw))); err != nil {
		s.log.Error("login link mail failed", "error", err)
		if derr := s.repo.DeleteLoginLink(sendCtx, id); derr != nil {
			s.log.Error("delete unsent login link", "link_id", id, "error", derr)
		}
		return ErrMailUnavailable
	}
	return nil
}

// VerifyLink consumes a login link and returns a new browser session.
func (s *Service) VerifyLink(ctx context.Context, raw string) (Session, error) {
	if raw == "" || len(raw) > maxTokenLength {
		return Session{}, ErrInvalidLoginToken
	}
	now := s.now()
	refresh := token.New()
	user, outcome, err := s.repo.ConsumeLinkAndIssue(ctx, LinkIssue{
		TokenHash:        token.Hash(raw),
		Now:              now,
		NewUserID:        token.NewID(),
		FamilyID:         token.NewID(),
		RefreshHash:      token.Hash(refresh),
		RefreshExpiresAt: now.Add(RefreshTTL),
	})
	if err != nil {
		return Session{}, err
	}
	if outcome != token.Consumed {
		return Session{}, ErrInvalidLoginToken
	}
	return s.session(user.ID, refresh, &user)
}

// Refresh rotates a browser refresh token and returns a new session.
func (s *Service) Refresh(ctx context.Context, raw string) (Session, error) {
	if raw == "" || len(raw) > maxTokenLength {
		return Session{}, ErrInvalidRefresh
	}
	now := s.now()
	refresh := token.New()
	res, err := s.repo.RotateRefresh(ctx, RefreshRotation{
		OldHash:      token.Hash(raw),
		Now:          now,
		Grace:        ReuseGrace,
		NewHash:      token.Hash(refresh),
		NewExpiresAt: now.Add(RefreshTTL),
	})
	if err != nil {
		return Session{}, err
	}
	switch res.Outcome {
	case token.Consumed:
		return s.session(res.UserID, refresh, nil)
	case token.Reused:
		s.log.Warn("browser refresh token reused within the grace period", "user_id", res.UserID, "family_id", res.FamilyID)
	case token.Revoked:
		s.log.Warn("browser refresh token reused; token family revoked", "user_id", res.UserID, "family_id", res.FamilyID)
	}
	return Session{}, ErrInvalidRefresh
}

func (s *Service) session(userID, refresh string, user *User) (Session, error) {
	access, err := s.tokens.Issue(userID)
	if err != nil {
		return Session{}, err
	}
	return Session{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(AccessTTL / time.Second), User: user}, nil
}

func (s *Service) linkURL(raw string) string {
	u, err := url.Parse(s.feBaseURL + "/auth/verify")
	if err != nil {
		return s.feBaseURL + "/auth/verify?token=" + url.QueryEscape(raw)
	}
	q := u.Query()
	q.Set("token", raw)
	u.RawQuery = q.Encode()
	return u.String()
}

func loginMail(to, link string) mailer.Message {
	return mailer.Message{
		To:      to,
		Subject: "Safe Infra 로그인 링크",
		Body: "아래 링크를 열어 Safe Infra에 로그인하세요.\n\n" + link +
			"\n\n이 링크는 15분 동안 1번만 쓸 수 있습니다. 요청하지 않았다면 이 메일을 무시하세요.\n",
	}
}

// NormalizeEmail returns the email in the form stored in users.email, or false when it is not a plain address.
func NormalizeEmail(raw string) (string, bool) {
	return normalizeEmail(raw)
}

// Why: only plain addr-spec input is accepted; display names, comments and quoted forms are rejected.
func normalizeEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > maxEmailLength || strings.ContainsAny(email, " \t\r\n<>\"(),;:\\[]") {
		return "", false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email {
		return "", false
	}
	return email, true
}
