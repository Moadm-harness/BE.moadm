package subscription

import (
	"context"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

// Result is the outcome recorded in webhook_events.result.
type Result string

const (
	ResultProcessed Result = "processed"
	ResultStale     Result = "stale"
	ResultIgnored   Result = "ignored"
	ResultUnmatched Result = "unmatched"
)

// ProcessWebhook records the event once and applies subscription.* events.
func (s *Service) ProcessWebhook(ctx context.Context, ev paddle.Event) (Result, error) {
	return "", nil
}

func (s *Service) apply(ctx context.Context, q db.DBTX, sub paddle.Subscription, version time.Time) (Result, error) {
	return "", nil
}
