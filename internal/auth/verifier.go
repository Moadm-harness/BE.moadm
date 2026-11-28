package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const (
	FreshTTL       = 5 * time.Minute
	StaleTTL       = time.Hour
	FailureBackoff = 30 * time.Second
	DefaultTimeout = 5 * time.Second
)

type Decision int

const (
	DecisionAllow Decision = iota + 1
	DecisionDeny
	DecisionUnavailable
)

type SubscriptionFetcher interface {
	GetSubscription(ctx context.Context, id string) (paddle.Subscription, error)
}

type VerifierConfig struct {
	Fetcher         SubscriptionFetcher
	AllowedPriceIDs []string
	Now             func() time.Time
	Timeout         time.Duration
	Logger          *slog.Logger
}

type Verifier struct {
	cfg VerifierConfig
}

func NewVerifier(cfg VerifierConfig) *Verifier {
	return nil
}

func (v *Verifier) Check(ctx context.Context, subscriptionID string) Decision {
	return 0
}
