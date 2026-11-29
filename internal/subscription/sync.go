package subscription

import (
	"context"
	"log/slog"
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
	// Why: a repeated event_id keeps its first webhook_events row, so this value is returned but never stored.
	ResultDuplicate Result = "duplicate"
)

// ProcessWebhook records the event once and applies subscription.* events.
func (s *Service) ProcessWebhook(ctx context.Context, ev paddle.Event) (Result, error) {
	var result Result
	err := s.db.InTx(ctx, func(q db.DBTX) error {
		inserted, err := insertWebhookEvent(ctx, q, ev, s.now().UTC())
		if err != nil {
			return err
		}
		if !inserted {
			result = ResultDuplicate
			return nil
		}
		result = ResultIgnored
		if ev.Subscription != nil {
			if result, err = s.apply(ctx, q, *ev.Subscription, ev.OccurredAt); err != nil {
				return err
			}
		}
		return setWebhookResult(ctx, q, ev.ID, result)
	})
	if err != nil {
		return "", err
	}
	if result == ResultIgnored || result == ResultUnmatched {
		slog.InfoContext(ctx, "webhook event not applied", "event_id", ev.ID, "event_type", ev.Type, "result", result)
	}
	return result, nil
}

func (s *Service) apply(ctx context.Context, q db.DBTX, sub paddle.Subscription, version time.Time) (Result, error) {
	status := Status(sub.Status)
	if !status.known() {
		slog.WarnContext(ctx, "unknown Paddle subscription status", "paddle_subscription_id", sub.ID, "status", sub.Status)
		return ResultIgnored, nil
	}

	owner, storedVersion, found, err := findOwnerAndVersion(ctx, q, sub.ID)
	if err != nil {
		return "", err
	}
	if !found {
		if sub.CustomUserID == "" {
			return ResultUnmatched, nil
		}
		exists, err := userExists(ctx, q, sub.CustomUserID)
		if err != nil {
			return "", err
		}
		if !exists {
			return ResultUnmatched, nil
		}
		owner = sub.CustomUserID
	}
	if found && version.UnixMicro() < storedVersion {
		return ResultStale, nil
	}

	price, known := s.catalog.firstKnownPrice(sub.PriceIDs)
	if !found && !known {
		slog.WarnContext(ctx, "new Paddle subscription has no configured price", "paddle_subscription_id", sub.ID)
		return ResultIgnored, nil
	}
	createdAt := sub.CreatedAt
	if createdAt.IsZero() {
		createdAt = version
	}
	err = upsertSubscription(ctx, q, subscriptionRecord{
		userID:      owner,
		paddleID:    sub.ID,
		customerID:  sub.CustomerID,
		status:      status,
		price:       price,
		periodStart: sub.CurrentPeriodStart,
		periodEnd:   sub.CurrentPeriodEnd,
		change:      sub.ScheduledChange,
		version:     version,
		createdAt:   createdAt,
		updatedAt:   s.now().UTC(),
	})
	if err != nil {
		return "", err
	}
	return ResultProcessed, nil
}
