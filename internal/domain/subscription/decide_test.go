package subscription_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
)

func observation(status, priceID, accountID string) subscription.Observation {
	start, end := periodStart, periodEnd
	var prices []string
	if priceID != "" {
		prices = []string{priceID}
	}
	return subscription.Observation{
		PaddleSubscriptionID: "sub_1",
		PaddleCustomerID:     "ctm_1",
		Status:               status,
		PriceIDs:             prices,
		CurrentPeriodStart:   &start,
		CurrentPeriodEnd:     &end,
		AccountID:            accountID,
		CreatedAt:            periodStart,
	}
}

func storedRow(status subscription.Status, version int64) *subscription.Subscription {
	start, end := periodStart, periodEnd
	return &subscription.Subscription{
		ID:                   "row-old",
		AccountID:            "acc-1",
		PaddleSubscriptionID: "sub_1",
		PaddleCustomerID:     "ctm_1",
		Status:               status,
		PlanCode:             "pro",
		PriceID:              monthlyPrice,
		Interval:             subscription.IntervalMonth,
		CurrentPeriodStart:   &start,
		CurrentPeriodEnd:     &end,
		Version:              version,
		CreatedAt:            periodStart.Add(-24 * time.Hour),
		UpdatedAt:            periodStart,
	}
}

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// sameRow compares times by instant, so the time zone or encoding of a time.Time does not matter.
func sameRow(a, b subscription.Subscription) bool {
	if !sameInstant(a.CurrentPeriodStart, b.CurrentPeriodStart) || !sameInstant(a.CurrentPeriodEnd, b.CurrentPeriodEnd) ||
		!a.CreatedAt.Equal(b.CreatedAt) || !a.UpdatedAt.Equal(b.UpdatedAt) {
		return false
	}
	if (a.ScheduledChange == nil) != (b.ScheduledChange == nil) {
		return false
	}
	if a.ScheduledChange != nil && (a.ScheduledChange.Action != b.ScheduledChange.Action || !a.ScheduledChange.EffectiveAt.Equal(b.ScheduledChange.EffectiveAt)) {
		return false
	}
	a.CurrentPeriodStart, a.CurrentPeriodEnd, a.ScheduledChange, a.CreatedAt, a.UpdatedAt = nil, nil, nil, time.Time{}, time.Time{}
	b.CurrentPeriodStart, b.CurrentPeriodEnd, b.ScheduledChange, b.CreatedAt, b.UpdatedAt = nil, nil, nil, time.Time{}, time.Time{}
	return reflect.DeepEqual(a, b)
}

func TestSubAC07_Decide_NewSubscriptionRow(t *testing.T) {
	version := periodStart.Add(5 * time.Second).UnixMicro()
	result, row := subscription.Decide(nil, observation("active", monthlyPrice, "acc-1"), version, true, catalog, newRow)
	if result != subscription.ResultProcessed || row == nil {
		t.Fatalf("Decide = %q, %+v, want processed with a row", result, row)
	}
	start, end := periodStart, periodEnd
	want := subscription.Subscription{
		ID:                   "row-new",
		AccountID:            "acc-1",
		PaddleSubscriptionID: "sub_1",
		PaddleCustomerID:     "ctm_1",
		Status:               subscription.StatusActive,
		PlanCode:             "pro",
		PriceID:              monthlyPrice,
		Interval:             subscription.IntervalMonth,
		CurrentPeriodStart:   &start,
		CurrentPeriodEnd:     &end,
		Version:              version,
		CreatedAt:            periodStart,
		UpdatedAt:            now,
	}
	if !sameRow(*row, want) {
		t.Errorf("row = %+v\nwant  %+v", *row, want)
	}

	t.Run("missing_created_at_uses_version_time", func(t *testing.T) {
		obs := observation("active", yearlyPrice, "acc-1")
		obs.CreatedAt = time.Time{}
		result, row := subscription.Decide(nil, obs, version, true, catalog, newRow)
		if result != subscription.ResultProcessed || row == nil {
			t.Fatalf("Decide = %q, %+v, want processed with a row", result, row)
		}
		if !row.CreatedAt.Equal(time.UnixMicro(version)) || row.Interval != subscription.IntervalYear {
			t.Errorf("createdAt = %v interval = %q, want %v year", row.CreatedAt, row.Interval, time.UnixMicro(version).UTC())
		}
	})
}

func TestSubAC12_Decide_CanceledWithUnknownPriceKeepsPlan(t *testing.T) {
	existing := storedRow(subscription.StatusActive, periodStart.UnixMicro())
	version := periodStart.Add(time.Hour).UnixMicro()
	obs := observation("canceled", unknownPrice, "")
	obs.CurrentPeriodStart, obs.CurrentPeriodEnd = nil, nil

	result, row := subscription.Decide(existing, obs, version, false, catalog, newRow)
	if result != subscription.ResultProcessed || row == nil {
		t.Fatalf("Decide = %q, %+v, want processed with a row", result, row)
	}
	if row.Status != subscription.StatusCanceled || row.Version != version {
		t.Errorf("status = %q version = %d, want canceled %d", row.Status, row.Version, version)
	}
	if row.PlanCode != "pro" || row.PriceID != monthlyPrice || row.Interval != subscription.IntervalMonth {
		t.Errorf("plan = %q price = %q interval = %q, want the stored pro %s month", row.PlanCode, row.PriceID, row.Interval, monthlyPrice)
	}
	if row.ID != existing.ID || row.AccountID != existing.AccountID || !row.CreatedAt.Equal(existing.CreatedAt) {
		t.Errorf("id = %q account = %q createdAt = %v, want the stored %q %q %v", row.ID, row.AccountID, row.CreatedAt, existing.ID, existing.AccountID, existing.CreatedAt)
	}
	if row.CurrentPeriodStart != nil || row.CurrentPeriodEnd != nil {
		t.Errorf("period = %v - %v, want both nil from the observation", row.CurrentPeriodStart, row.CurrentPeriodEnd)
	}
}

func TestSubEC08_Decide_OlderVersionIsStale(t *testing.T) {
	stored := periodStart.Add(10 * time.Second).UnixMicro()

	t.Run("older_version_is_stale", func(t *testing.T) {
		existing := storedRow(subscription.StatusPastDue, stored)
		result, row := subscription.Decide(existing, observation("active", monthlyPrice, "acc-1"), stored-1, true, catalog, newRow)
		if result != subscription.ResultStale || row != nil {
			t.Errorf("Decide = %q, %+v, want stale without a row", result, row)
		}
	})
	t.Run("same_version_is_applied", func(t *testing.T) {
		existing := storedRow(subscription.StatusActive, stored)
		result, row := subscription.Decide(existing, observation("past_due", monthlyPrice, "acc-1"), stored, true, catalog, newRow)
		if result != subscription.ResultProcessed || row == nil || row.Status != subscription.StatusPastDue {
			t.Errorf("Decide = %q, %+v, want processed with status past_due", result, row)
		}
	})
}

func TestSubEC09_Decide_OwnerNotFoundIsUnmatched(t *testing.T) {
	version := periodStart.UnixMicro()
	cases := map[string]string{
		"no_account_id":      "",
		"account_not_stored": "acc-ghost",
	}
	for name, accountID := range cases {
		t.Run(name, func(t *testing.T) {
			result, row := subscription.Decide(nil, observation("active", monthlyPrice, accountID), version, false, catalog, newRow)
			if result != subscription.ResultUnmatched || row != nil {
				t.Errorf("Decide = %q, %+v, want unmatched without a row", result, row)
			}
		})
	}
	t.Run("stored_row_keeps_its_owner", func(t *testing.T) {
		existing := storedRow(subscription.StatusActive, version)
		result, row := subscription.Decide(existing, observation("past_due", monthlyPrice, ""), version+1, false, catalog, newRow)
		if result != subscription.ResultProcessed || row == nil || row.AccountID != existing.AccountID {
			t.Errorf("Decide = %q, %+v, want processed for the stored owner %q", result, row, existing.AccountID)
		}
	})
}

func TestSubEC10_Decide_UnknownStatusOrNewUnknownPriceIsIgnored(t *testing.T) {
	version := periodStart.Add(time.Hour).UnixMicro()
	cases := []struct {
		name          string
		existing      *subscription.Subscription
		obs           subscription.Observation
		accountExists bool
	}{
		{"unknown_status_new_row", nil, observation("weird", monthlyPrice, "acc-1"), true},
		{"unknown_status_stored_row", storedRow(subscription.StatusActive, periodStart.UnixMicro()), observation("weird", monthlyPrice, "acc-1"), true},
		{"unknown_status_before_owner_check", nil, observation("weird", monthlyPrice, ""), false},
		{"new_row_unknown_price", nil, observation("active", unknownPrice, "acc-1"), true},
		{"new_row_without_items", nil, observation("active", "", "acc-1"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, row := subscription.Decide(tc.existing, tc.obs, version, tc.accountExists, catalog, newRow)
			if result != subscription.ResultIgnored || row != nil {
				t.Errorf("Decide = %q, %+v, want ignored without a row", result, row)
			}
		})
	}
}

func TestSinglePrice_Decide_OnlyTheSoldPriceCreatesARow(t *testing.T) {
	monthlyOnly := subscription.NewCatalog(monthlyPrice, "")
	version := periodStart.Add(5 * time.Second).UnixMicro()

	result, row := subscription.Decide(nil, observation("active", monthlyPrice, "acc-1"), version, true, monthlyOnly, newRow)
	if result != subscription.ResultProcessed || row == nil || row.Interval != subscription.IntervalMonth || row.PriceID != monthlyPrice {
		t.Fatalf("Decide(sold price) = %q, %+v, want a monthly row", result, row)
	}

	// A price that is not sold, and an empty price ID, must never match the missing yearly price.
	empty := observation("active", monthlyPrice, "acc-1")
	empty.PriceIDs = []string{""}
	cases := map[string]subscription.Observation{
		"yearly_not_sold": observation("active", yearlyPrice, "acc-1"),
		"empty_price_id":  empty,
		"no_price":        observation("active", "", "acc-1"),
	}
	for name, obs := range cases {
		t.Run(name, func(t *testing.T) {
			result, row := subscription.Decide(nil, obs, version, true, monthlyOnly, newRow)
			if result != subscription.ResultIgnored || row != nil {
				t.Errorf("Decide = %q, %+v, want ignored without a row", result, row)
			}
		})
	}
}
