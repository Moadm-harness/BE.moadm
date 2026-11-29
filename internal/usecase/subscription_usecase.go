package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

// Why: with the 8 second Paddle call this stays under the server's 15 second WriteTimeout.
const applyTimeout = 3 * time.Second

// SubscriptionUsecase reads and changes subscriptions, applies Paddle webhooks, and answers entitlement checks.
type SubscriptionUsecase struct {
	subs    SubscriptionRepository
	gateway PaddleGateway
	catalog subscription.Catalog
	clock   clock.Clock
	rand    io.Reader
}

// NewSubscriptionUsecase returns a SubscriptionUsecase.
func NewSubscriptionUsecase(subs SubscriptionRepository, gateway PaddleGateway, catalog subscription.Catalog, c clock.Clock, rand io.Reader) *SubscriptionUsecase {
	return &SubscriptionUsecase{subs: subs, gateway: gateway, catalog: catalog, clock: c, rand: rand}
}

// Plans returns the plans with their Paddle price IDs.
func (u *SubscriptionUsecase) Plans() []subscription.Plan {
	return u.catalog.Plans()
}

// Own returns the subscription to show the account, or nil when the account has none.
func (u *SubscriptionUsecase) Own(ctx context.Context, accountID string) (*subscription.Subscription, error) {
	s, err := u.subs.FindOwn(ctx, accountID)
	if errors.Is(err, subscription.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("구독 조회 실패: %w", err)
	}
	return &s, nil
}

// ScheduleCancellation cancels the account's valid subscription at the end of the billing period.
func (u *SubscriptionUsecase) ScheduleCancellation(ctx context.Context, accountID string) (subscription.Subscription, error) {
	current, err := u.valid(ctx, accountID)
	if err != nil {
		return subscription.Subscription{}, err
	}
	if c := current.ScheduledChange; c != nil && c.Action == subscription.ActionCancel {
		return subscription.Subscription{}, subscription.ErrCancellationAlreadyScheduled
	}
	return u.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Snapshot, error) {
		return u.gateway.CancelAtPeriodEnd(ctx, current.PaddleSubscriptionID)
	})
}

// RemoveCancellation removes the scheduled cancellation of the account's valid subscription.
func (u *SubscriptionUsecase) RemoveCancellation(ctx context.Context, accountID string) (subscription.Subscription, error) {
	current, err := u.valid(ctx, accountID)
	if err != nil {
		return subscription.Subscription{}, err
	}
	if c := current.ScheduledChange; c == nil || c.Action != subscription.ActionCancel {
		return subscription.Subscription{}, subscription.ErrNoScheduledCancellation
	}
	return u.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Snapshot, error) {
		return u.gateway.RemoveScheduledChange(ctx, current.PaddleSubscriptionID)
	})
}

// ChangeInterval moves the account's valid subscription to the price of interval.
func (u *SubscriptionUsecase) ChangeInterval(ctx context.Context, accountID string, interval subscription.Interval) (subscription.Subscription, error) {
	current, err := u.valid(ctx, accountID)
	if err != nil {
		return subscription.Subscription{}, err
	}
	// Why: Paddle rejects item changes on past_due subscriptions, and a price change would conflict with a scheduled change.
	if current.ScheduledChange != nil || current.Status == subscription.StatusPastDue {
		return subscription.Subscription{}, subscription.ErrNotChangeable
	}
	if current.Interval == interval {
		return subscription.Subscription{}, subscription.ErrSameInterval
	}
	priceID, ok := u.catalog.PriceID(current.PlanCode, interval)
	// Why: a plan may sell only one interval, and then there is nothing to change to. That is a refusal, not a server fault.
	if !ok {
		return subscription.Subscription{}, subscription.ErrNotChangeable
	}
	return u.changeInPaddle(ctx, current.PaddleSubscriptionID, func(ctx context.Context) (paddle.Snapshot, error) {
		return u.gateway.ChangePrice(ctx, current.PaddleSubscriptionID, priceID)
	})
}

// EntitledProducts returns the product codes the account may use.
func (u *SubscriptionUsecase) EntitledProducts(ctx context.Context, accountID string) ([]string, error) {
	current, err := u.subs.FindValid(ctx, accountID)
	if errors.Is(err, subscription.ErrNotFound) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("권한 조회 실패: %w", err)
	}
	return u.catalog.Products(current.PlanCode), nil
}

// Backfill copies the Paddle state of paddleSubscriptionID into the subscriptions table for accountID.
// Why: subscriptions linked by the old CLI may lack custom_data.account_id, so the linked account overrides it.
// The Paddle updated_at is the version, so a later webhook still wins and running it again changes nothing.
func (u *SubscriptionUsecase) Backfill(ctx context.Context, accountID, paddleSubscriptionID string) (subscription.Result, error) {
	snap, err := u.gateway.GetSubscription(ctx, paddleSubscriptionID)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPaymentProvider, err)
	}
	if snap.ID != paddleSubscriptionID || snap.UpdatedAt.IsZero() {
		return "", fmt.Errorf("%w: Paddle 응답의 구독 ID 또는 updated_at이 올바르지 않습니다", ErrPaymentProvider)
	}
	snap.AccountID = accountID
	cand, err := u.candidate()
	if err != nil {
		return "", err
	}
	result, err := u.subs.ApplyObservation(ctx, observationOf(snap), snap.UpdatedAt.UnixMicro(), cand, u.decide)
	if err != nil {
		return "", fmt.Errorf("구독 %s 반영 실패: %w", paddleSubscriptionID, err)
	}
	if result != subscription.ResultProcessed && result != subscription.ResultStale {
		return result, nil
	}
	// Why: Decide keeps the account of an existing row, so a webhook that stored this subscription under another
	// account would leave the linked account without access while the result still says processed.
	row, err := u.subs.FindByPaddleID(ctx, paddleSubscriptionID)
	if err != nil {
		return "", fmt.Errorf("구독 %s 반영 후 조회 실패: %w", paddleSubscriptionID, err)
	}
	if row.AccountID != accountID {
		return "", fmt.Errorf("%w: 구독 %s는 이미 다른 계정(%s)에 저장되어 있습니다", ErrSubscriptionOwnedByOther, paddleSubscriptionID, row.AccountID)
	}
	return result, nil
}

// ProcessWebhook records a verified Paddle event once and applies its subscription state.
func (u *SubscriptionUsecase) ProcessWebhook(ctx context.Context, ev paddle.Event) (subscription.Result, error) {
	cand, err := u.candidate()
	if err != nil {
		return "", err
	}
	domainEvent := subscription.Event{ID: ev.ID, Type: ev.Type, OccurredAt: ev.OccurredAt}
	if ev.Subscription != nil {
		obs := observationOf(*ev.Subscription)
		domainEvent.Observation = &obs
	}
	result, err := u.subs.ApplyEvent(ctx, domainEvent, ev.OccurredAt.UnixMicro(), cand, u.decide)
	if err != nil {
		return "", fmt.Errorf("webhook 이벤트 %s 반영 실패: %w", ev.ID, err)
	}
	return result, nil
}

func (u *SubscriptionUsecase) valid(ctx context.Context, accountID string) (subscription.Subscription, error) {
	current, err := u.subs.FindValid(ctx, accountID)
	if err != nil {
		return subscription.Subscription{}, fmt.Errorf("유효 구독 조회 실패: %w", err)
	}
	return current, nil
}

// Why: the Paddle call stays outside the transaction, so a slow Paddle does not hold the SQLite write lock.
func (u *SubscriptionUsecase) changeInPaddle(ctx context.Context, paddleID string, call func(context.Context) (paddle.Snapshot, error)) (subscription.Subscription, error) {
	snap, err := call(ctx)
	if err != nil {
		return subscription.Subscription{}, fmt.Errorf("%w: %w", ErrPaymentProvider, err)
	}
	if snap.ID != paddleID || snap.UpdatedAt.IsZero() {
		return subscription.Subscription{}, fmt.Errorf("%w: Paddle 응답의 구독 ID 또는 updated_at이 올바르지 않습니다", ErrPaymentProvider)
	}
	cand, err := u.candidate()
	if err != nil {
		return subscription.Subscription{}, err
	}
	// Why: Paddle has already changed the subscription, so the local copy is saved even when the client has gone away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	defer cancel()
	result, err := u.subs.ApplyObservation(ctx, observationOf(snap), snap.UpdatedAt.UnixMicro(), cand, u.decide)
	if err != nil {
		return subscription.Subscription{}, fmt.Errorf("구독 %s의 Paddle 응답 반영 실패: %w", paddleID, err)
	}
	if result != subscription.ResultProcessed && result != subscription.ResultStale {
		return subscription.Subscription{}, fmt.Errorf("구독 %s의 Paddle 응답 반영 결과가 %s입니다", paddleID, result)
	}
	row, err := u.subs.FindByPaddleID(ctx, paddleID)
	if err != nil {
		return subscription.Subscription{}, fmt.Errorf("구독 %s의 Paddle 응답 반영 후 조회 실패: %w", paddleID, err)
	}
	return row, nil
}

func (u *SubscriptionUsecase) decide(existing *subscription.Subscription, obs subscription.Observation, version int64, accountExists bool, cand subscription.Candidate) (subscription.Result, *subscription.Subscription) {
	return subscription.Decide(existing, obs, version, accountExists, u.catalog, cand)
}

func (u *SubscriptionUsecase) candidate() (subscription.Candidate, error) {
	id, err := token.NewUUID(u.rand)
	if err != nil {
		return subscription.Candidate{}, fmt.Errorf("새 구독 ID 생성 실패: %w", err)
	}
	return subscription.Candidate{ID: id, Now: u.clock.Now()}, nil
}

func observationOf(s paddle.Snapshot) subscription.Observation {
	obs := subscription.Observation{
		PaddleSubscriptionID: s.ID,
		PaddleCustomerID:     s.CustomerID,
		Status:               s.Status,
		PriceIDs:             s.PriceIDs,
		CurrentPeriodStart:   s.CurrentPeriodStart,
		CurrentPeriodEnd:     s.CurrentPeriodEnd,
		AccountID:            s.AccountID,
		CreatedAt:            s.CreatedAt,
	}
	if c := s.ScheduledChange; c != nil {
		obs.ScheduledChange = &subscription.ScheduledChange{Action: c.Action, EffectiveAt: c.EffectiveAt}
	}
	return obs
}
