package subscription_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

func TestAC06_ListPlans(t *testing.T) {
	e := newEnv(t)
	rec := serve(e.h.ListPlans, http.MethodGet, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Plans []struct {
			Code     string   `json:"code"`
			Products []string `json:"products"`
			Prices   []struct {
				Interval      string `json:"interval"`
				PaddlePriceID string `json:"paddlePriceId"`
			} `json:"prices"`
		} `json:"plans"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if len(body.Plans) != 1 {
		t.Fatalf("plans = %d, want 1", len(body.Plans))
	}
	plan := body.Plans[0]
	if plan.Code != "pro" || !reflect.DeepEqual(plan.Products, []string{"ai-kit"}) {
		t.Errorf("plan = %q %v, want pro [ai-kit]", plan.Code, plan.Products)
	}
	prices := map[string]string{}
	for _, p := range plan.Prices {
		prices[p.Interval] = p.PaddlePriceID
	}
	if !reflect.DeepEqual(prices, map[string]string{"month": monthlyPrice, "year": yearlyPrice}) {
		t.Errorf("prices = %v, want month %s and year %s", prices, monthlyPrice, yearlyPrice)
	}
}

func TestAC08_NoSubscriptionHistory(t *testing.T) {
	e := newEnv(t)
	e.addUser(t, "user-1")
	rec := serve(e.h.GetSubscription, http.MethodGet, "user-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if sub := decodeSub(t, rec); sub != nil {
		t.Errorf("subscription = %+v, want null", sub)
	}
}

func TestAC09_ScheduleCancellation(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))
	resp := scheduled(paddleSub("sub_1", "", "active", monthlyPrice), "cancel")
	resp.UpdatedAt = t0.Add(time.Hour)
	e.gw.resp = resp

	rec := serve(e.h.ScheduleCancellation, http.MethodPost, "user-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if calls := e.gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"cancel", "sub_1", ""}}) {
		t.Errorf("gateway calls = %v, want one cancel of sub_1", calls)
	}
	sub := decodeSub(t, rec)
	if sub == nil {
		t.Fatal("subscription = null")
	}
	if sub.Status != "active" {
		t.Errorf("status = %q, want active", sub.Status)
	}
	if c := sub.change(t); c == nil || c.Action != "cancel" || c.EffectiveAt != "2026-12-29T00:00:00Z" {
		t.Errorf("scheduledChange = %+v, want cancel at 2026-12-29T00:00:00Z", c)
	}

	t.Run("stale Paddle response returns the stored row", func(t *testing.T) {
		e := newEnv(t)
		e.addUser(t, "user-1")
		e.seed(t, "evt_newer", t0.Add(2*time.Hour), paddleSub("sub_1", "user-1", "active", monthlyPrice))
		stale := scheduled(paddleSub("sub_1", "", "active", monthlyPrice), "cancel")
		stale.UpdatedAt = t0.Add(time.Hour)
		e.gw.resp = stale

		rec := serve(e.h.ScheduleCancellation, http.MethodPost, "user-1", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}
		sub := decodeSub(t, rec)
		if sub == nil || sub.Status != "active" {
			t.Fatalf("subscription = %+v, want the stored active row", sub)
		}
		if c := sub.change(t); c != nil {
			t.Errorf("scheduledChange = %+v, want null from the stored row", c)
		}
	})
}

func TestAC10_RemoveCancellation(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "cancel"))
	resp := paddleSub("sub_1", "", "active", monthlyPrice)
	resp.UpdatedAt = t0.Add(time.Hour)
	e.gw.resp = resp

	rec := serve(e.h.RemoveCancellation, http.MethodDelete, "user-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if calls := e.gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"remove", "sub_1", ""}}) {
		t.Errorf("gateway calls = %v, want one remove of sub_1", calls)
	}
	sub := decodeSub(t, rec)
	if sub == nil {
		t.Fatal("subscription = null")
	}
	if c := sub.change(t); c != nil {
		t.Errorf("scheduledChange = %+v, want null", c)
	}
}

func TestAC11_ChangeIntervalToYear(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))
	resp := paddleSub("sub_1", "", "active", yearlyPrice)
	resp.UpdatedAt = t0.Add(time.Hour)
	e.gw.resp = resp

	rec := serve(e.h.ChangeInterval, http.MethodPatch, "user-1", `{"interval":"year"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if calls := e.gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"change", "sub_1", yearlyPrice}}) {
		t.Errorf("gateway calls = %v, want one change of sub_1 to %s", calls, yearlyPrice)
	}
	if sub := decodeSub(t, rec); sub == nil || sub.Interval != "year" {
		t.Errorf("subscription = %+v, want interval year", sub)
	}
}

type operation struct {
	name    string
	method  string
	body    string
	handler func(e *env) http.HandlerFunc
}

var operations = []operation{
	{"cancel", http.MethodPost, "", func(e *env) http.HandlerFunc { return e.h.ScheduleCancellation }},
	{"remove cancellation", http.MethodDelete, "", func(e *env) http.HandlerFunc { return e.h.RemoveCancellation }},
	{"change interval", http.MethodPatch, `{"interval":"year"}`, func(e *env) http.HandlerFunc { return e.h.ChangeInterval }},
}

func TestEC11_NoValidSubscription(t *testing.T) {
	histories := map[string]func(t *testing.T, e *env){
		"no history": func(t *testing.T, e *env) { e.addUser(t, "user-1") },
		"canceled only": func(t *testing.T, e *env) {
			e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "canceled", monthlyPrice))
		},
	}
	for historyName, setup := range histories {
		for _, op := range operations {
			t.Run(historyName+"/"+op.name, func(t *testing.T) {
				e := newEnv(t)
				setup(t, e)
				rec := serve(op.handler(e), op.method, "user-1", op.body)

				expectError(t, rec, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND")
				if calls := e.gw.Calls(); len(calls) != 0 {
					t.Errorf("gateway calls = %v, want none", calls)
				}
			})
		}
	}
}

func TestEC12_CancellationAlreadyScheduled(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "cancel"))

	rec := serve(e.h.ScheduleCancellation, http.MethodPost, "user-1", "")
	expectError(t, rec, http.StatusConflict, "CANCELLATION_ALREADY_SCHEDULED")
	if calls := e.gw.Calls(); len(calls) != 0 {
		t.Errorf("gateway calls = %v, want none", calls)
	}
}

func TestEC13_NoScheduledCancellation(t *testing.T) {
	cases := map[string]paddle.Subscription{
		"no scheduled change":    paddleSub("sub_1", "user-1", "active", monthlyPrice),
		"pause scheduled change": scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "pause"),
	}
	for name, sub := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.seedUser(t, "user-1", sub)
			rec := serve(e.h.RemoveCancellation, http.MethodDelete, "user-1", "")
			expectError(t, rec, http.StatusConflict, "NO_SCHEDULED_CANCELLATION")
		})
	}
}

func TestEC14_SameOrInvalidInterval(t *testing.T) {
	t.Run("same interval", func(t *testing.T) {
		e := newEnv(t)
		e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))
		rec := serve(e.h.ChangeInterval, http.MethodPatch, "user-1", `{"interval":"month"}`)
		expectError(t, rec, http.StatusConflict, "SAME_INTERVAL")
	})

	for name, body := range map[string]string{
		"unknown value": `{"interval":"week"}`,
		"empty value":   `{"interval":""}`,
		"missing field": `{}`,
		"wrong type":    `{"interval":1}`,
		"invalid JSON":  `{"interval":`,
	} {
		t.Run("invalid "+name, func(t *testing.T) {
			e := newEnv(t)
			e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))
			rec := serve(e.h.ChangeInterval, http.MethodPatch, "user-1", body)
			expectError(t, rec, http.StatusBadRequest, "INVALID_INTERVAL")
		})
	}

	t.Run("invalid interval is checked before the subscription lookup", func(t *testing.T) {
		e := newEnv(t)
		e.addUser(t, "user-1")
		rec := serve(e.h.ChangeInterval, http.MethodPatch, "user-1", `{"interval":"week"}`)
		expectError(t, rec, http.StatusBadRequest, "INVALID_INTERVAL")
	})
}

func TestEC15_SubscriptionNotChangeable(t *testing.T) {
	cases := map[string]struct {
		sub  paddle.Subscription
		body string
	}{
		"cancel scheduled":                {scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "cancel"), `{"interval":"year"}`},
		"pause scheduled":                 {scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "pause"), `{"interval":"year"}`},
		"past_due":                        {paddleSub("sub_1", "user-1", "past_due", monthlyPrice), `{"interval":"year"}`},
		"past_due with same interval":     {paddleSub("sub_1", "user-1", "past_due", monthlyPrice), `{"interval":"month"}`},
		"cancel scheduled, same interval": {scheduled(paddleSub("sub_1", "user-1", "active", monthlyPrice), "cancel"), `{"interval":"month"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.seedUser(t, "user-1", tc.sub)
			rec := serve(e.h.ChangeInterval, http.MethodPatch, "user-1", tc.body)

			expectError(t, rec, http.StatusConflict, "SUBSCRIPTION_NOT_CHANGEABLE")
			if calls := e.gw.Calls(); len(calls) != 0 {
				t.Errorf("gateway calls = %v, want none", calls)
			}
		})
	}
}

func TestEC16_PaymentProviderError(t *testing.T) {
	failures := map[string]error{
		"api error": fmt.Errorf("%w: status 500", paddle.ErrProvider),
		"timeout":   fmt.Errorf("%w: %w", paddle.ErrProvider, context.DeadlineExceeded),
	}
	for failureName, failure := range failures {
		for _, op := range operations {
			t.Run(failureName+"/"+op.name, func(t *testing.T) {
				e := newEnv(t)
				sub := paddleSub("sub_1", "user-1", "active", monthlyPrice)
				if op.name == "remove cancellation" {
					sub = scheduled(sub, "cancel")
				}
				e.seedUser(t, "user-1", sub)
				before := e.snapshot(t, "subscriptions")
				e.gw.err = failure

				rec := serve(op.handler(e), op.method, "user-1", op.body)

				expectError(t, rec, http.StatusBadGateway, "PAYMENT_PROVIDER_ERROR")
				if calls := e.gw.Calls(); len(calls) != 1 {
					t.Errorf("gateway calls = %v, want 1", calls)
				}
				if after := e.snapshot(t, "subscriptions"); after != before {
					t.Errorf("subscriptions changed:\nbefore %s\nafter  %s", before, after)
				}
			})
		}
	}
}
