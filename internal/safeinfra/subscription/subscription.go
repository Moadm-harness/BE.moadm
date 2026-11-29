package subscription

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

// ErrUnavailable means Paddle could not be reached and no recent verdict is cached.
var ErrUnavailable = errors.New("subscription: the subscription check is unavailable")

// ErrNoLink means no subscription is linked to the user.
var ErrNoLink = errors.New("subscription: no subscription is linked to the user")

// ErrUserNotFound means no user has the email.
var ErrUserNotFound = errors.New("subscription: no user has this email")

// Checker decides whether a user may call a tool.
type Checker interface {
	Allow(ctx context.Context, userID, toolName string) (bool, error)
}

// AlwaysAllow is the Checker used when Paddle is not configured.
type AlwaysAllow struct{}

// Allow reports whether the user may call the tool. It always allows.
func (AlwaysAllow) Allow(context.Context, string, string) (bool, error) {
	return true, nil
}

// Link is one user with the Paddle subscription linked to it.
type Link struct {
	Email          string
	SubscriptionID string
	UpdatedAt      time.Time
}

// Links finds the Paddle subscription linked to a user. It returns ErrNoLink when there is none.
type Links interface {
	SubscriptionFor(ctx context.Context, userID string) (string, error)
}

type verifier interface {
	Check(ctx context.Context, subscriptionID string) auth.Decision
}

// PaddleConfig is what the Paddle checker needs. Zero Now and Logger mean time.Now and a discard logger.
type PaddleConfig struct {
	APIKey          string
	BaseURL         string
	AllowedPriceIDs []string
	Now             func() time.Time
	Logger          *slog.Logger
}

// Paddle allows a user whose linked subscription is active or trialing with an allowed price.
type Paddle struct {
	links    Links
	verifier verifier
}

var _ Checker = (*Paddle)(nil)

// NewPaddle returns a Paddle checker. Verdicts are cached per subscription id by internal/auth.Verifier.
func NewPaddle(links Links, cfg PaddleConfig) *Paddle {
	return &Paddle{
		links: links,
		verifier: auth.NewVerifier(auth.VerifierConfig{
			Fetcher:         paddle.NewClient(paddle.Config{APIKey: cfg.APIKey, BaseURL: cfg.BaseURL}),
			AllowedPriceIDs: cfg.AllowedPriceIDs,
			Now:             cfg.Now,
			Logger:          cfg.Logger,
		}),
	}
}

// Allow reports whether the user's linked subscription allows tools. It returns ErrUnavailable when Paddle
// cannot be reached and no verdict of the last hour exists.
func (p *Paddle) Allow(ctx context.Context, userID, _ string) (bool, error) {
	id, err := p.links.SubscriptionFor(ctx, userID)
	if errors.Is(err, ErrNoLink) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch p.verifier.Check(ctx, id) {
	case auth.DecisionAllow:
		return true, nil
	case auth.DecisionUnavailable:
		return false, ErrUnavailable
	default:
		return false, nil
	}
}
