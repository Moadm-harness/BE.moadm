package subscription_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
)

const (
	monthlyPrice = "pri_month"
	yearlyPrice  = "pri_year"
	unknownPrice = "pri_unknown"
)

var (
	catalog     = subscription.NewCatalog(monthlyPrice, yearlyPrice)
	periodStart = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	periodEnd   = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	now         = time.Date(2026, 5, 2, 9, 0, 0, 0, time.UTC)
	newRow      = subscription.Candidate{ID: "row-new", Now: now}
)

func TestSubAC06_Catalog_ProPlanWithBothPrices(t *testing.T) {
	plans := catalog.Plans()
	if len(plans) != 1 {
		t.Fatalf("plans = %+v, want one plan", plans)
	}
	p := plans[0]
	if p.Code != "pro" || !reflect.DeepEqual(p.Products, []string{"ai-kit", "saas-info"}) {
		t.Errorf("plan = %q %v, want pro [ai-kit saas-info]", p.Code, p.Products)
	}
	prices := map[subscription.Interval]string{}
	for _, price := range p.Prices {
		prices[price.Interval] = price.PaddlePriceID
	}
	want := map[subscription.Interval]string{subscription.IntervalMonth: monthlyPrice, subscription.IntervalYear: yearlyPrice}
	if !reflect.DeepEqual(prices, want) {
		t.Errorf("prices = %v, want %v", prices, want)
	}
}

func TestSubAC14_Status_GrantsOnlyActiveTrialingPastDue(t *testing.T) {
	cases := map[subscription.Status]bool{
		subscription.StatusActive:   true,
		subscription.StatusTrialing: true,
		subscription.StatusPastDue:  true,
		subscription.StatusPaused:   false,
		subscription.StatusCanceled: false,
		"weird":                     false,
	}
	for status, want := range cases {
		if got := status.Grants(); got != want {
			t.Errorf("Status(%q).Grants() = %v, want %v", status, got, want)
		}
	}
}

func TestSinglePrice_Catalog_SellsOnlyTheSetInterval(t *testing.T) {
	cases := map[string]struct {
		catalog subscription.Catalog
		sells   subscription.Interval
		missing subscription.Interval
		priceID string
	}{
		"monthly_only": {subscription.NewCatalog(monthlyPrice, ""), subscription.IntervalMonth, subscription.IntervalYear, monthlyPrice},
		"yearly_only":  {subscription.NewCatalog("", yearlyPrice), subscription.IntervalYear, subscription.IntervalMonth, yearlyPrice},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			prices := tc.catalog.Plans()[0].Prices
			if len(prices) != 1 || prices[0].Interval != tc.sells || prices[0].PaddlePriceID != tc.priceID {
				t.Fatalf("prices = %+v, want only %s %s", prices, tc.sells, tc.priceID)
			}
			if id, ok := tc.catalog.PriceID(subscription.PlanPro, tc.sells); !ok || id != tc.priceID {
				t.Errorf("PriceID(%s) = %q, %v, want %q", tc.sells, id, ok, tc.priceID)
			}
			// Why: an empty ID must never look like a price, or any webhook item with an empty price would match it.
			if id, ok := tc.catalog.PriceID(subscription.PlanPro, tc.missing); ok || id != "" {
				t.Errorf("PriceID(%s) = %q, %v, want none", tc.missing, id, ok)
			}
		})
	}
}
