package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
)

var (
	subCatalog = subscription.NewCatalog("pri_month", "pri_year")
	subStart   = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	subEnd     = time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
)

// decideSpy runs subscription.Decide (or fn when set) and counts the calls.
type decideSpy struct {
	calls int
	fn    subscription.DecideFunc
}

func (s *decideSpy) decide(existing *subscription.Subscription, obs subscription.Observation, version int64, accountExists bool, cand subscription.Candidate) (subscription.Result, *subscription.Subscription) {
	s.calls++
	if s.fn != nil {
		return s.fn(existing, obs, version, accountExists, cand)
	}
	return subscription.Decide(existing, obs, version, accountExists, subCatalog, cand)
}

func subObservation(paddleID, accountID, status string) *subscription.Observation {
	start, end := subStart, subEnd
	return &subscription.Observation{
		PaddleSubscriptionID: paddleID,
		PaddleCustomerID:     "ctm_" + paddleID,
		Status:               status,
		PriceIDs:             []string{"pri_month"},
		CurrentPeriodStart:   &start,
		CurrentPeriodEnd:     &end,
		AccountID:            accountID,
		CreatedAt:            subStart,
	}
}

func subEvent(id, eventType string, at time.Time, obs *subscription.Observation) subscription.Event {
	return subscription.Event{ID: id, Type: eventType, OccurredAt: at, Observation: obs}
}

func candidate(n int) subscription.Candidate {
	return subscription.Candidate{ID: fmt.Sprintf("10000000-0000-4000-8000-%012d", n), Now: baseTime}
}

func eventResult(t *testing.T, db *sql.DB, eventID string) string {
	t.Helper()
	var result sql.NullString
	if err := db.QueryRow(`SELECT result FROM subscription_webhook_events WHERE event_id = ?`, eventID).Scan(&result); err != nil {
		t.Errorf("read subscription_webhook_events %s: %v", eventID, err)
	}
	return result.String
}

// insertSubscriptionRow writes a row straight to the table. A failure is reported and the test goes on.
func insertSubscriptionRow(t *testing.T, db *sql.DB, n int, accountID, status string, createdAt time.Time) string {
	t.Helper()
	paddleID := fmt.Sprintf("sub_%d", n)
	_, err := db.Exec(`INSERT INTO subscriptions (id, account_id, paddle_subscription_id, paddle_customer_id, status, plan_code, price_id,
		billing_interval, current_period_start, current_period_end, scheduled_change_action, scheduled_change_at, paddle_occurred_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'pro', 'pri_month', 'month', ?, ?, NULL, NULL, ?, ?, ?)`,
		candidate(n).ID, accountID, paddleID, "ctm_"+paddleID, status,
		clock.Format(subStart), clock.Format(subEnd), subStart.UnixMicro(), clock.Format(createdAt), clock.Format(createdAt))
	if err != nil {
		t.Errorf("insert subscription %s: %v", paddleID, err)
	}
	return paddleID
}

func TestSubEC07_ApplyEvent_RepeatedEventIDIsDuplicate(t *testing.T) {
	db := openDB(t)
	createAccount(t, repository.NewAccountRepository(db), accountID(1), "dup-event@example.com")
	repo := repository.NewSubscriptionRepository(db)
	ctx := context.Background()
	spy := &decideSpy{}

	first, err := repo.ApplyEvent(ctx, subEvent("evt_1", "subscription.created", subStart, subObservation("sub_1", accountID(1), "active")),
		subStart.UnixMicro(), candidate(1), spy.decide)
	if err != nil || first != subscription.ResultProcessed {
		t.Errorf("first ApplyEvent = %q, %v, want processed", first, err)
	}
	later := subStart.Add(time.Hour)
	again, err := repo.ApplyEvent(ctx, subEvent("evt_1", "subscription.updated", later, subObservation("sub_1", accountID(1), "past_due")),
		later.UnixMicro(), candidate(2), spy.decide)
	if err != nil || again != subscription.ResultDuplicate {
		t.Errorf("repeated ApplyEvent = %q, %v, want duplicate", again, err)
	}
	if spy.calls != 1 {
		t.Errorf("decide calls = %d, want 1 (the repeated event is not decided again)", spy.calls)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM subscriptions WHERE paddle_subscription_id = 'sub_1' AND status = 'active'`); n != 1 {
		t.Errorf("active sub_1 rows = %d, want 1 (unchanged)", n)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM subscription_webhook_events`); n != 1 {
		t.Errorf("subscription_webhook_events rows = %d, want 1", n)
	}
	if got := eventResult(t, db, "evt_1"); got != string(subscription.ResultProcessed) {
		t.Errorf("stored result = %q, want processed", got)
	}
}

func TestSubEC09_ApplyEvent_OwnerNotFoundIsUnmatched(t *testing.T) {
	cases := map[string]string{
		"no_account_id":   "",
		"unknown_account": accountID(99),
	}
	for name, owner := range cases {
		t.Run(name, func(t *testing.T) {
			db := openDB(t)
			createAccount(t, repository.NewAccountRepository(db), accountID(1), "owner@example.com")
			repo := repository.NewSubscriptionRepository(db)
			spy := &decideSpy{}
			got, err := repo.ApplyEvent(context.Background(), subEvent("evt_1", "subscription.created", subStart, subObservation("sub_1", owner, "active")),
				subStart.UnixMicro(), candidate(1), spy.decide)
			if err != nil || got != subscription.ResultUnmatched {
				t.Errorf("ApplyEvent = %q, %v, want unmatched", got, err)
			}
			if n := count(t, db, `SELECT COUNT(*) FROM subscriptions`); n != 0 {
				t.Errorf("subscriptions rows = %d, want 0", n)
			}
			if got := eventResult(t, db, "evt_1"); got != string(subscription.ResultUnmatched) {
				t.Errorf("stored result = %q, want unmatched", got)
			}
		})
	}
}

func TestSubEC10_ApplyEvent_NonSubscriptionEventIsIgnored(t *testing.T) {
	db := openDB(t)
	repo := repository.NewSubscriptionRepository(db)
	spy := &decideSpy{}
	got, err := repo.ApplyEvent(context.Background(), subEvent("evt_txn", "transaction.completed", subStart, nil), subStart.UnixMicro(), candidate(1), spy.decide)
	if err != nil || got != subscription.ResultIgnored {
		t.Errorf("ApplyEvent = %q, %v, want ignored", got, err)
	}
	if spy.calls != 0 {
		t.Errorf("decide calls = %d, want 0 for an event without an observation", spy.calls)
	}
	if got := eventResult(t, db, "evt_txn"); got != string(subscription.ResultIgnored) {
		t.Errorf("stored result = %q, want ignored", got)
	}
}

func TestSubAC12_ApplyEvent_UpdateKeepsIDAccountAndCreatedAt(t *testing.T) {
	db := openDB(t)
	accounts := repository.NewAccountRepository(db)
	createAccount(t, accounts, accountID(1), "first-owner@example.com")
	createAccount(t, accounts, accountID(2), "second@example.com")
	repo := repository.NewSubscriptionRepository(db)
	ctx := context.Background()

	if got, err := repo.ApplyEvent(ctx, subEvent("evt_1", "subscription.created", subStart, subObservation("sub_1", accountID(1), "active")),
		subStart.UnixMicro(), candidate(1), (&decideSpy{}).decide); err != nil || got != subscription.ResultProcessed {
		t.Errorf("created ApplyEvent = %q, %v, want processed", got, err)
	}

	later := subStart.Add(time.Hour)
	var seen *subscription.Subscription
	override := &decideSpy{fn: func(existing *subscription.Subscription, obs subscription.Observation, version int64, _ bool, _ subscription.Candidate) (subscription.Result, *subscription.Subscription) {
		seen = existing
		return subscription.ResultProcessed, &subscription.Subscription{
			ID: "other-row-id", AccountID: accountID(2), PaddleSubscriptionID: obs.PaddleSubscriptionID, PaddleCustomerID: obs.PaddleCustomerID,
			Status: subscription.StatusCanceled, PlanCode: "pro", PriceID: "pri_month", Interval: subscription.IntervalMonth,
			Version: version, CreatedAt: later.Add(48 * time.Hour), UpdatedAt: later,
		}
	}}
	got, err := repo.ApplyEvent(ctx, subEvent("evt_2", "subscription.canceled", later, subObservation("sub_1", accountID(2), "canceled")),
		later.UnixMicro(), candidate(2), override.decide)
	if err != nil || got != subscription.ResultProcessed {
		t.Errorf("canceled ApplyEvent = %q, %v, want processed", got, err)
	}
	if seen == nil || seen.AccountID != accountID(1) {
		t.Errorf("decide got existing = %+v, want the stored row of the first owner", seen)
	}

	var id, owner, status, created string
	if err := db.QueryRow(`SELECT id, account_id, status, created_at FROM subscriptions WHERE paddle_subscription_id = 'sub_1'`).
		Scan(&id, &owner, &status, &created); err != nil {
		t.Fatalf("read sub_1: %v", err)
	}
	if status != string(subscription.StatusCanceled) {
		t.Errorf("status = %q, want canceled", status)
	}
	if id != candidate(1).ID || owner != accountID(1) || created != clock.Format(subStart) {
		t.Errorf("id, account_id, created_at = %q %q %q, want the first values %q %q %q", id, owner, created, candidate(1).ID, accountID(1), clock.Format(subStart))
	}
}

func TestSubAC13_FindValid_NewestValidRow(t *testing.T) {
	ctx := context.Background()
	t.Run("newest_valid_row", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "valid@example.com")
		insertSubscriptionRow(t, db, 1, accountID(1), "active", subStart)
		want := insertSubscriptionRow(t, db, 2, accountID(1), "past_due", subStart.Add(time.Hour))
		insertSubscriptionRow(t, db, 3, accountID(1), "canceled", subStart.Add(2*time.Hour))
		got, err := repository.NewSubscriptionRepository(db).FindValid(ctx, accountID(1))
		if err != nil || got.PaddleSubscriptionID != want {
			t.Errorf("FindValid = %q, %v, want %s", got.PaddleSubscriptionID, err, want)
		}
	})
	t.Run("same_created_at_uses_the_later_row", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "tie@example.com")
		insertSubscriptionRow(t, db, 1, accountID(1), "active", subStart)
		want := insertSubscriptionRow(t, db, 2, accountID(1), "trialing", subStart)
		got, err := repository.NewSubscriptionRepository(db).FindValid(ctx, accountID(1))
		if err != nil || got.PaddleSubscriptionID != want {
			t.Errorf("FindValid = %q, %v, want %s", got.PaddleSubscriptionID, err, want)
		}
	})
	t.Run("no_valid_row", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "none@example.com")
		insertSubscriptionRow(t, db, 1, accountID(1), "canceled", subStart)
		insertSubscriptionRow(t, db, 2, accountID(1), "paused", subStart.Add(time.Hour))
		if _, err := repository.NewSubscriptionRepository(db).FindValid(ctx, accountID(1)); !errors.Is(err, subscription.ErrNotFound) {
			t.Errorf("FindValid = %v, want subscription.ErrNotFound", err)
		}
	})
}

func TestSubAC12_FindOwn_ValidRowFirstElseNewest(t *testing.T) {
	ctx := context.Background()
	t.Run("valid_row_before_newer_canceled", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "own@example.com")
		want := insertSubscriptionRow(t, db, 1, accountID(1), "active", subStart)
		insertSubscriptionRow(t, db, 2, accountID(1), "canceled", subStart.Add(time.Hour))
		got, err := repository.NewSubscriptionRepository(db).FindOwn(ctx, accountID(1))
		if err != nil || got.PaddleSubscriptionID != want {
			t.Errorf("FindOwn = %q, %v, want %s", got.PaddleSubscriptionID, err, want)
		}
	})
	t.Run("no_valid_row_gives_the_newest", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "ended@example.com")
		insertSubscriptionRow(t, db, 1, accountID(1), "canceled", subStart)
		want := insertSubscriptionRow(t, db, 2, accountID(1), "paused", subStart.Add(time.Hour))
		got, err := repository.NewSubscriptionRepository(db).FindOwn(ctx, accountID(1))
		if err != nil || got.PaddleSubscriptionID != want || got.Status != subscription.StatusPaused {
			t.Errorf("FindOwn = %q %q, %v, want %s paused", got.PaddleSubscriptionID, got.Status, err, want)
		}
	})
	t.Run("no_rows", func(t *testing.T) {
		db := openDB(t)
		createAccount(t, repository.NewAccountRepository(db), accountID(1), "empty@example.com")
		if _, err := repository.NewSubscriptionRepository(db).FindOwn(ctx, accountID(1)); !errors.Is(err, subscription.ErrNotFound) {
			t.Errorf("FindOwn = %v, want subscription.ErrNotFound", err)
		}
	})
}
