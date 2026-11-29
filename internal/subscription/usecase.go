package subscription

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const applyTimeout = 5 * time.Second

// Service runs the subscription queries, Paddle changes, entitlements, and webhook sync.
type Service struct {
	db      *db.DB
	catalog *Catalog
	gateway PaddleGateway
	now     func() time.Time
}

// NewService returns a Service.
func NewService(d *db.DB, catalog *Catalog, gateway PaddleGateway, now func() time.Time) *Service {
	return &Service{db: d, catalog: catalog, gateway: gateway, now: now}
}

// Own returns the latest valid subscription of the user, else the latest one, else nil.
func (s *Service) Own(ctx context.Context, userID string) (*Subscription, error) {
	return findOwn(ctx, s.db, userID)
}

// ScheduleCancellation cancels the valid subscription of the user at the end of the billing period.
func (s *Service) ScheduleCancellation(ctx context.Context, userID string) (*Subscription, error) {
	current, err := s.valid(ctx, userID)
	if err != nil {
		return nil, err
	}
	if current.ScheduledChange != nil && current.ScheduledChange.Action == actionCancel {
		return nil, ErrCancellationAlreadyScheduled
	}
	return s.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Subscription, error) {
		return s.gateway.CancelAtPeriodEnd(ctx, current.PaddleSubscriptionID)
	})
}

// RemoveCancellation removes the scheduled cancellation of the valid subscription of the user.
func (s *Service) RemoveCancellation(ctx context.Context, userID string) (*Subscription, error) {
	current, err := s.valid(ctx, userID)
	if err != nil {
		return nil, err
	}
	if current.ScheduledChange == nil || current.ScheduledChange.Action != actionCancel {
		return nil, ErrNoScheduledCancellation
	}
	return s.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Subscription, error) {
		return s.gateway.RemoveScheduledChange(ctx, current.PaddleSubscriptionID)
	})
}

// ChangeInterval moves the valid subscription of the user to the price of interval.
func (s *Service) ChangeInterval(ctx context.Context, userID, interval string) (*Subscription, error) {
	if interval != intervalMonth && interval != intervalYear {
		return nil, ErrInvalidInterval
	}
	current, err := s.valid(ctx, userID)
	if err != nil {
		return nil, err
	}
	// Why: Paddle rejects item changes on past_due subscriptions, and a price change would conflict with a scheduled change.
	if current.ScheduledChange != nil || current.Status == StatusPastDue {
		return nil, ErrNotChangeable
	}
	if current.Interval == interval {
		return nil, ErrSameInterval
	}
	priceID, ok := s.catalog.priceID(current.PlanCode, interval)
	if !ok {
		return nil, fmt.Errorf("plan %q has no %s price", current.PlanCode, interval)
	}
	return s.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Subscription, error) {
		return s.gateway.ChangePrice(ctx, current.PaddleSubscriptionID, priceID)
	})
}

func (s *Service) valid(ctx context.Context, userID string) (*Subscription, error) {
	current, err := findValid(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrNotFound
	}
	return current, nil
}

// Why: the Paddle call stays outside the transaction because the single SQLite connection would block every request meanwhile.
func (s *Service) changeInPaddle(ctx context.Context, paddleID string, call func(context.Context) (paddle.Subscription, error)) (*Subscription, error) {
	updated, err := call(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPaymentProvider, err)
	}

	// Why: Paddle already changed the subscription, so the local copy is saved even when the client has gone away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	defer cancel()
	var row *Subscription
	err = s.db.InTx(ctx, func(q db.DBTX) error {
		result, err := s.apply(ctx, q, updated, updated.UpdatedAt)
		if err != nil {
			return err
		}
		if result != ResultProcessed && result != ResultStale {
			return fmt.Errorf("apply Paddle response: result %s", result)
		}
		row, err = findByPaddleID(ctx, q, paddleID)
		if err == nil && row == nil {
			err = errors.New("subscription row not found after apply")
		}
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "store Paddle response; the next webhook will repair the row",
			"paddle_subscription_id", paddleID, "err", err)
		return nil, err
	}
	return row, nil
}
