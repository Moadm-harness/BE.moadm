package usecase_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

const (
	subMonthlyPrice = "pri_month"
	subYearlyPrice  = "pri_year"
)

var (
	subStart = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	subEnd   = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
)

// fakeSubscriptions holds one valid subscription and counts ApplyObservation calls.
type fakeSubscriptions struct {
	valid   *subscription.Subscription
	stored  subscription.Subscription
	result  subscription.Result
	applied int
	lastObs subscription.Observation
	version int64
}

func (f *fakeSubscriptions) ApplyEvent(context.Context, subscription.Event, int64, subscription.Candidate, subscription.DecideFunc) (subscription.Result, error) {
	return subscription.ResultIgnored, nil
}

func (f *fakeSubscriptions) ApplyObservation(_ context.Context, obs subscription.Observation, version int64, _ subscription.Candidate, _ subscription.DecideFunc) (subscription.Result, error) {
	f.applied++
	f.lastObs, f.version = obs, version
	return f.result, nil
}

func (f *fakeSubscriptions) FindValid(context.Context, string) (subscription.Subscription, error) {
	if f.valid == nil {
		return subscription.Subscription{}, subscription.ErrNotFound
	}
	return *f.valid, nil
}

func (f *fakeSubscriptions) FindOwn(ctx context.Context, accountID string) (subscription.Subscription, error) {
	return f.FindValid(ctx, accountID)
}

func (f *fakeSubscriptions) FindByPaddleID(context.Context, string) (subscription.Subscription, error) {
	return f.stored, nil
}

type fakePaddle struct {
	calls []string
	snap  paddle.Snapshot
	err   error
}

func (g *fakePaddle) GetSubscription(_ context.Context, id string) (paddle.Snapshot, error) {
	g.calls = append(g.calls, "get "+id)
	return g.snap, g.err
}

func (g *fakePaddle) CancelAtPeriodEnd(_ context.Context, id string) (paddle.Snapshot, error) {
	g.calls = append(g.calls, "cancel "+id)
	return g.snap, g.err
}

func (g *fakePaddle) RemoveScheduledChange(_ context.Context, id string) (paddle.Snapshot, error) {
	g.calls = append(g.calls, "remove "+id)
	return g.snap, g.err
}

func (g *fakePaddle) ChangePrice(_ context.Context, id, priceID string) (paddle.Snapshot, error) {
	g.calls = append(g.calls, "change "+id+" "+priceID)
	return g.snap, g.err
}

func newSubscriptionUsecase(subs usecase.SubscriptionRepository, gw usecase.PaddleGateway) *usecase.SubscriptionUsecase {
	return usecase.NewSubscriptionUsecase(subs, gw, subscription.NewCatalog(subMonthlyPrice, subYearlyPrice), clock.System{}, rand.Reader)
}

func validSub(status subscription.Status, action string) *subscription.Subscription {
	start, end := subStart, subEnd
	s := &subscription.Subscription{
		ID: "row-1", AccountID: "acc-1", PaddleSubscriptionID: "sub_1", PaddleCustomerID: "ctm_1",
		Status: status, PlanCode: "pro", PriceID: subMonthlyPrice, Interval: subscription.IntervalMonth,
		CurrentPeriodStart: &start, CurrentPeriodEnd: &end, Version: subStart.UnixMicro(), CreatedAt: subStart, UpdatedAt: subStart,
	}
	if action != "" {
		s.ScheduledChange = &subscription.ScheduledChange{Action: action, EffectiveAt: subEnd}
	}
	return s
}

func snapshotOf(id string, change *paddle.ScheduledChange, updatedAt time.Time) paddle.Snapshot {
	start, end := subStart, subEnd
	return paddle.Snapshot{
		ID: id, CustomerID: "ctm_1", Status: "active", PriceIDs: []string{subMonthlyPrice},
		CurrentPeriodStart: &start, CurrentPeriodEnd: &end, ScheduledChange: change, CreatedAt: subStart, UpdatedAt: updatedAt,
	}
}

func TestSubAC09_ScheduleCancellation_StaleResponseReturnsStoredRow(t *testing.T) {
	newer := *validSub(subscription.StatusActive, "")
	newer.Version = subStart.Add(2 * time.Hour).UnixMicro()
	subs := &fakeSubscriptions{valid: validSub(subscription.StatusActive, ""), stored: newer, result: subscription.ResultStale}
	gw := &fakePaddle{snap: snapshotOf("sub_1", &paddle.ScheduledChange{Action: "cancel", EffectiveAt: subEnd}, subStart.Add(time.Hour))}

	got, err := newSubscriptionUsecase(subs, gw).ScheduleCancellation(context.Background(), "acc-1")
	if err != nil {
		t.Fatalf("ScheduleCancellation: %v", err)
	}
	if !slices.Equal(gw.calls, []string{"cancel sub_1"}) {
		t.Errorf("Paddle calls = %v, want one cancel of sub_1", gw.calls)
	}
	if subs.applied != 1 {
		t.Errorf("ApplyObservation calls = %d, want 1", subs.applied)
	}
	if got.PaddleSubscriptionID != "sub_1" || got.Version != newer.Version || got.ScheduledChange != nil {
		t.Errorf("result = %+v, want the stored newer row (version %d, no scheduled change)", got, newer.Version)
	}
}

func TestSubEC15_ChangeInterval_NotChangeableBeforeSameInterval(t *testing.T) {
	cases := map[string]*subscription.Subscription{
		"past_due":         validSub(subscription.StatusPastDue, ""),
		"cancel_scheduled": validSub(subscription.StatusActive, "cancel"),
		"pause_scheduled":  validSub(subscription.StatusActive, "pause"),
	}
	for name, current := range cases {
		t.Run(name, func(t *testing.T) {
			gw := &fakePaddle{}
			_, err := newSubscriptionUsecase(&fakeSubscriptions{valid: current}, gw).ChangeInterval(context.Background(), "acc-1", subscription.IntervalMonth)
			if !errors.Is(err, subscription.ErrNotChangeable) {
				t.Errorf("ChangeInterval(same interval) = %v, want ErrNotChangeable before ErrSameInterval", err)
			}
			if len(gw.calls) != 0 {
				t.Errorf("Paddle calls = %v, want none", gw.calls)
			}
		})
	}
}

func TestSubEC16_Operations_ProviderFailureIsPaymentProvider(t *testing.T) {
	ops := []struct {
		name    string
		current *subscription.Subscription
		run     func(*usecase.SubscriptionUsecase) error
	}{
		{"cancel", validSub(subscription.StatusActive, ""), func(u *usecase.SubscriptionUsecase) error {
			_, err := u.ScheduleCancellation(context.Background(), "acc-1")
			return err
		}},
		{"remove_cancellation", validSub(subscription.StatusActive, "cancel"), func(u *usecase.SubscriptionUsecase) error {
			_, err := u.RemoveCancellation(context.Background(), "acc-1")
			return err
		}},
		{"change_interval", validSub(subscription.StatusActive, ""), func(u *usecase.SubscriptionUsecase) error {
			_, err := u.ChangeInterval(context.Background(), "acc-1", subscription.IntervalYear)
			return err
		}},
	}
	failures := map[string]func(*fakePaddle){
		"gateway_error":          func(g *fakePaddle) { g.err = fmt.Errorf("%w: status 500", paddle.ErrProvider) },
		"gateway_timeout":        func(g *fakePaddle) { g.err = fmt.Errorf("%w: %w", paddle.ErrProvider, context.DeadlineExceeded) },
		"other_subscription_id":  func(g *fakePaddle) { g.snap = snapshotOf("sub_other", nil, subStart.Add(time.Hour)) },
		"response_no_updated_at": func(g *fakePaddle) { g.snap = snapshotOf("sub_1", nil, time.Time{}) },
	}
	for failureName, fail := range failures {
		for _, op := range ops {
			t.Run(failureName+"/"+op.name, func(t *testing.T) {
				subs := &fakeSubscriptions{valid: op.current, stored: *op.current, result: subscription.ResultProcessed}
				gw := &fakePaddle{}
				fail(gw)
				err := op.run(newSubscriptionUsecase(subs, gw))
				if !errors.Is(err, usecase.ErrPaymentProvider) {
					t.Errorf("error = %v, want ErrPaymentProvider", err)
				}
				if len(gw.calls) != 1 {
					t.Errorf("Paddle calls = %v, want 1", gw.calls)
				}
				if subs.applied != 0 {
					t.Errorf("ApplyObservation calls = %d, want 0 (the database is not changed)", subs.applied)
				}
			})
		}
	}
}

func TestBackfill_OverridesAccountAndUsesPaddleUpdatedAtAsVersion(t *testing.T) {
	updated := subStart.Add(time.Hour)
	snap := snapshotOf("sub_1", nil, updated)
	snap.AccountID = "custom-data-account"
	subs := &fakeSubscriptions{result: subscription.ResultProcessed, stored: *validSub(subscription.StatusActive, "")}
	gw := &fakePaddle{snap: snap}

	got, err := newSubscriptionUsecase(subs, gw).Backfill(context.Background(), "acc-1", "sub_1")
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if got != subscription.ResultProcessed {
		t.Errorf("result = %q, want processed", got)
	}
	if !slices.Equal(gw.calls, []string{"get sub_1"}) {
		t.Errorf("Paddle calls = %v, want one get of sub_1", gw.calls)
	}
	if subs.lastObs.AccountID != "acc-1" {
		t.Errorf("observation account = %q, want the linked account acc-1", subs.lastObs.AccountID)
	}
	if subs.version != updated.UnixMicro() {
		t.Errorf("version = %d, want Paddle updated_at %d", subs.version, updated.UnixMicro())
	}
}

func TestBackfill_PaddleFailureOrWrongSubscriptionAppliesNothing(t *testing.T) {
	cases := map[string]*fakePaddle{
		"paddle_error":       {err: errors.New("boom")},
		"other_subscription": {snap: snapshotOf("sub_other", nil, subStart.Add(time.Hour))},
		"no_updated_at":      {snap: snapshotOf("sub_1", nil, time.Time{})},
	}
	for name, gw := range cases {
		t.Run(name, func(t *testing.T) {
			subs := &fakeSubscriptions{result: subscription.ResultProcessed}
			_, err := newSubscriptionUsecase(subs, gw).Backfill(context.Background(), "acc-1", "sub_1")
			if !errors.Is(err, usecase.ErrPaymentProvider) {
				t.Fatalf("error = %v, want ErrPaymentProvider", err)
			}
			if subs.applied != 0 {
				t.Errorf("ApplyObservation calls = %d, want 0", subs.applied)
			}
		})
	}
}

func TestBackfill_StoredUnderAnotherAccountIsAnError(t *testing.T) {
	stored := *validSub(subscription.StatusActive, "")
	stored.AccountID = "acc-other"
	subs := &fakeSubscriptions{result: subscription.ResultProcessed, stored: stored}
	gw := &fakePaddle{snap: snapshotOf("sub_1", nil, subStart.Add(time.Hour))}

	_, err := newSubscriptionUsecase(subs, gw).Backfill(context.Background(), "acc-1", "sub_1")
	if !errors.Is(err, usecase.ErrSubscriptionOwnedByOther) {
		t.Fatalf("error = %v, want ErrSubscriptionOwnedByOther", err)
	}
}

func TestSinglePrice_ChangeInterval_NoPriceForTheTargetIsNotChangeable(t *testing.T) {
	subs := &fakeSubscriptions{valid: validSub(subscription.StatusActive, ""), result: subscription.ResultProcessed}
	gw := &fakePaddle{}
	u := usecase.NewSubscriptionUsecase(subs, gw, subscription.NewCatalog(subMonthlyPrice, ""), clock.System{}, rand.Reader)
	_, err := u.ChangeInterval(context.Background(), "acc-1", subscription.IntervalYear)
	if !errors.Is(err, subscription.ErrNotChangeable) {
		t.Fatalf("error = %v, want ErrNotChangeable", err)
	}
	if len(gw.calls) != 0 {
		t.Errorf("Paddle calls = %v, want none", gw.calls)
	}
}
