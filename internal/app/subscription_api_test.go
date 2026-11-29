package app_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const (
	subscriptionPath = "/v1/subscription"
	cancellationPath = "/v1/subscription/cancellation"
	effectiveAtText  = "2026-02-01T00:00:00.000Z"
)

type subscriptionOp struct {
	name   string
	method string
	path   string
	body   any
}

var subscriptionOps = []subscriptionOp{
	{"cancel", http.MethodPost, cancellationPath, nil},
	{"remove_cancellation", http.MethodDelete, cancellationPath, nil},
	{"change_interval", http.MethodPatch, subscriptionPath, `{"interval":"year"}`},
}

func TestSubAC06_Plans_ListsProWithBothPrices(t *testing.T) {
	e := newEnv(t, withSubscription())
	r := e.do(http.MethodGet, "/v1/plans", "", nil)
	expectStatus(t, r, http.StatusOK)
	var body struct {
		Plans []struct {
			Code     string   `json:"code"`
			Name     string   `json:"name"`
			Products []string `json:"products"`
			Prices   []struct {
				Interval      string `json:"interval"`
				PaddlePriceID string `json:"paddlePriceId"`
			} `json:"prices"`
		} `json:"plans"`
	}
	r.decode(t, &body)
	if len(body.Plans) != 1 {
		t.Fatalf("plans = %s, want one plan", r.Body)
	}
	plan := body.Plans[0]
	if plan.Code != "pro" || plan.Name == "" || !reflect.DeepEqual(plan.Products, []string{"ai-kit", "saas-info"}) {
		t.Errorf("plan = %+v, want code pro, a name, and products [ai-kit saas-info]", plan)
	}
	prices := map[string]string{}
	for _, p := range plan.Prices {
		prices[p.Interval] = p.PaddlePriceID
	}
	if want := map[string]string{"month": testMonthlyPrice, "year": testYearlyPrice}; !reflect.DeepEqual(prices, want) {
		t.Errorf("prices = %v, want %v", prices, want)
	}
}

func TestSubAC08_Subscription_NoHistoryIsNull(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc := e.newAccountWithoutSubscription()
	r := e.do(http.MethodGet, subscriptionPath, bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	if got := compactBody(t, r); got != `{"subscription":null}` {
		t.Errorf("body = %s, want {\"subscription\":null}", got)
	}
}

func TestSubAC09_Cancellation_SchedulesAtPeriodEnd(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, paddleID := e.subscribedAccount(storedSub{status: "active"})
	gw.reply(snapshotOf(paddleID, "active", testMonthlyPrice, &paddle.ScheduledChange{Action: "cancel", EffectiveAt: paddleEnd}), nil)

	r := e.do(http.MethodPost, cancellationPath, bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	if calls := gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"cancel", paddleID, ""}}) {
		t.Errorf("Paddle calls = %v, want one cancel of %s", calls, paddleID)
	}
	sub := decodeSubscription(t, r)
	if sub == nil || sub.Status != "active" {
		t.Fatalf("subscription = %+v, want status active", sub)
	}
	if c := sub.change(t); c == nil || c.Action != "cancel" || c.EffectiveAt != effectiveAtText {
		t.Errorf("scheduledChange = %+v, want cancel at %s", c, effectiveAtText)
	}
}

func TestSubAC10_Cancellation_RemoveClearsScheduledChange(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, paddleID := e.subscribedAccount(storedSub{status: "active", scheduledAction: "cancel"})
	gw.reply(snapshotOf(paddleID, "active", testMonthlyPrice, nil), nil)

	r := e.do(http.MethodDelete, cancellationPath, bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	if calls := gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"remove", paddleID, ""}}) {
		t.Errorf("Paddle calls = %v, want one remove of %s", calls, paddleID)
	}
	sub := decodeSubscription(t, r)
	if sub == nil {
		t.Fatal("subscription = null, want the subscription")
	}
	if c := sub.change(t); c != nil {
		t.Errorf("scheduledChange = %+v, want null", c)
	}
}

func TestSubAC11_ChangeInterval_MonthToYear(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, paddleID := e.subscribedAccount(storedSub{status: "active"})
	gw.reply(snapshotOf(paddleID, "active", testYearlyPrice, nil), nil)

	r := e.do(http.MethodPatch, subscriptionPath, bearer(acc.Token), `{"interval":"year"}`)
	expectStatus(t, r, http.StatusOK)
	if calls := gw.Calls(); !reflect.DeepEqual(calls, []gatewayCall{{"change", paddleID, testYearlyPrice}}) {
		t.Errorf("Paddle calls = %v, want one change of %s to %s", calls, paddleID, testYearlyPrice)
	}
	if sub := decodeSubscription(t, r); sub == nil || sub.Interval != "year" {
		t.Errorf("subscription = %+v, want interval year", sub)
	}
}

func TestSubAC13_Entitlements_ActiveGrantsAIKit(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc, _ := e.subscribedAccount(storedSub{status: "active"})
	if got := e.productsOf(acc); got != `["ai-kit","saas-info"]` {
		t.Errorf("products = %s, want [\"ai-kit\",\"saas-info\"]", got)
	}
}

func TestSubAC14_Entitlements_PastDueOrTrialingGrantsAIKit(t *testing.T) {
	for _, status := range []string{"past_due", "trialing"} {
		t.Run(status, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc, _ := e.subscribedAccount(storedSub{status: status})
			if got := e.productsOf(acc); got != `["ai-kit","saas-info"]` {
				t.Errorf("products = %s, want [\"ai-kit\",\"saas-info\"]", got)
			}
		})
	}
}

func TestSubEC04_SubscriptionAPIs_RequireValidToken(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc := e.newAccountWithoutSubscription()
	routes := append([]subscriptionOp{
		{"get_subscription", http.MethodGet, subscriptionPath, nil},
		{"get_entitlements", http.MethodGet, "/v1/entitlements", nil},
	}, subscriptionOps...)
	for _, rt := range routes {
		t.Run(rt.name+"/no_token", func(t *testing.T) {
			expectError(t, e.do(rt.method, rt.path, "", rt.body), http.StatusUnauthorized, "UNAUTHORIZED")
		})
		t.Run(rt.name+"/malformed_token", func(t *testing.T) {
			expectError(t, e.do(rt.method, rt.path, "Bearer not.a.jwt", rt.body), http.StatusUnauthorized, "UNAUTHORIZED")
		})
	}
	t.Run("expired_token", func(t *testing.T) {
		e.clock.Set(startTime.Add(24*time.Hour + 31*time.Second))
		defer e.clock.Set(startTime)
		for _, rt := range routes {
			expectError(t, e.do(rt.method, rt.path, bearer(acc.Token), rt.body), http.StatusUnauthorized, "UNAUTHORIZED")
		}
	})
}

func TestSubEC11_Operations_NoValidSubscriptionIs404(t *testing.T) {
	histories := map[string]func(e *testEnv) account{
		"no_history":    func(e *testEnv) account { return e.newAccountWithoutSubscription() },
		"canceled_only": func(e *testEnv) account { acc, _ := e.subscribedAccount(storedSub{status: "canceled"}); return acc },
	}
	for historyName, setup := range histories {
		for _, op := range subscriptionOps {
			t.Run(historyName+"/"+op.name, func(t *testing.T) {
				gw := &fakeGateway{}
				e := newEnv(t, withPaddle(gw))
				acc := setup(e)
				expectError(t, e.do(op.method, op.path, bearer(acc.Token), op.body), http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND")
				if calls := gw.Calls(); len(calls) != 0 {
					t.Errorf("Paddle calls = %v, want none", calls)
				}
			})
		}
	}
}

func TestSubEC12_Cancel_AlreadyScheduledIs409(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, _ := e.subscribedAccount(storedSub{status: "active", scheduledAction: "cancel"})
	expectError(t, e.do(http.MethodPost, cancellationPath, bearer(acc.Token), nil), http.StatusConflict, "CANCELLATION_ALREADY_SCHEDULED")
	if calls := gw.Calls(); len(calls) != 0 {
		t.Errorf("Paddle calls = %v, want none", calls)
	}
}

func TestSubEC13_RemoveCancellation_NothingScheduledIs409(t *testing.T) {
	for name, action := range map[string]string{"no_scheduled_change": "", "pause_scheduled": "pause"} {
		t.Run(name, func(t *testing.T) {
			gw := &fakeGateway{}
			e := newEnv(t, withPaddle(gw))
			acc, _ := e.subscribedAccount(storedSub{status: "active", scheduledAction: action})
			expectError(t, e.do(http.MethodDelete, cancellationPath, bearer(acc.Token), nil), http.StatusConflict, "NO_SCHEDULED_CANCELLATION")
			if calls := gw.Calls(); len(calls) != 0 {
				t.Errorf("Paddle calls = %v, want none", calls)
			}
		})
	}
}

func TestSubEC14_ChangeInterval_SameOrInvalidInterval(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, _ := e.subscribedAccount(storedSub{status: "active"})
	none := e.newAccountWithoutSubscription()
	auth := bearer(acc.Token)

	t.Run("same_interval", func(t *testing.T) {
		expectError(t, e.do(http.MethodPatch, subscriptionPath, auth, `{"interval":"month"}`), http.StatusConflict, "SAME_INTERVAL")
	})
	invalidRequest := map[string]string{
		"empty_body":    ``,
		"array":         `[]`,
		"syntax_error":  `{"interval":`,
		"number":        `{"interval":1}`,
		"unknown_field": `{"interval":"year","extra":1}`,
		"empty_object":  `{}`,
		"null":          `{"interval":null}`,
	}
	for name, body := range invalidRequest {
		t.Run("invalid_request/"+name, func(t *testing.T) {
			expectError(t, e.do(http.MethodPatch, subscriptionPath, auth, body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
	invalidInterval := map[string]string{
		"empty_string": `{"interval":""}`,
		"week":         `{"interval":"week"}`,
		"capitalized":  `{"interval":"Month"}`,
	}
	for name, body := range invalidInterval {
		t.Run("invalid_interval/"+name, func(t *testing.T) {
			expectError(t, e.do(http.MethodPatch, subscriptionPath, auth, body), http.StatusBadRequest, "INVALID_INTERVAL")
		})
	}
	t.Run("body_is_checked_before_the_subscription_lookup", func(t *testing.T) {
		expectError(t, e.do(http.MethodPatch, subscriptionPath, bearer(none.Token), `{"interval":"week"}`), http.StatusBadRequest, "INVALID_INTERVAL")
		expectError(t, e.do(http.MethodPatch, subscriptionPath, bearer(none.Token), `{}`), http.StatusBadRequest, "INVALID_REQUEST")
	})
	if calls := gw.Calls(); len(calls) != 0 {
		t.Errorf("Paddle calls = %v, want none", calls)
	}
}

func TestSubEC15_ChangeInterval_NotChangeableIs409(t *testing.T) {
	cases := map[string]storedSub{
		"cancel_scheduled": {status: "active", scheduledAction: "cancel"},
		"pause_scheduled":  {status: "active", scheduledAction: "pause"},
		"past_due":         {status: "past_due"},
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			gw := &fakeGateway{}
			e := newEnv(t, withPaddle(gw))
			acc, _ := e.subscribedAccount(s)
			expectError(t, e.do(http.MethodPatch, subscriptionPath, bearer(acc.Token), `{"interval":"year"}`), http.StatusConflict, "SUBSCRIPTION_NOT_CHANGEABLE")
			if calls := gw.Calls(); len(calls) != 0 {
				t.Errorf("Paddle calls = %v, want none", calls)
			}
		})
	}
}

func TestSubEC16_Operations_PaddleFailureIs502(t *testing.T) {
	failures := map[string]error{
		"api_error": fmt.Errorf("%w: status 500", paddle.ErrProvider),
		"timeout":   fmt.Errorf("%w: %w", paddle.ErrProvider, context.DeadlineExceeded),
	}
	for failureName, failure := range failures {
		for _, op := range subscriptionOps {
			t.Run(failureName+"/"+op.name, func(t *testing.T) {
				gw := &fakeGateway{}
				e := newEnv(t, withPaddle(gw))
				s := storedSub{status: "active"}
				if op.name == "remove_cancellation" {
					s.scheduledAction = "cancel"
				}
				acc, _ := e.subscribedAccount(s)
				before := e.tableSnapshot("subscriptions")
				gw.reply(paddle.Snapshot{}, failure)

				expectError(t, e.do(op.method, op.path, bearer(acc.Token), op.body), http.StatusBadGateway, "PAYMENT_PROVIDER_ERROR")
				if calls := gw.Calls(); len(calls) != 1 {
					t.Errorf("Paddle calls = %v, want 1", calls)
				}
				if after := e.tableSnapshot("subscriptions"); after != before {
					t.Errorf("subscriptions changed:\nbefore %s\nafter  %s", before, after)
				}
			})
		}
	}
}

func TestSubEC17_Entitlements_NoValidSubscriptionIsEmpty(t *testing.T) {
	histories := map[string]func(e *testEnv) account{
		"no_history": func(e *testEnv) account { return e.newAccountWithoutSubscription() },
		"canceled":   func(e *testEnv) account { acc, _ := e.subscribedAccount(storedSub{status: "canceled"}); return acc },
		"paused":     func(e *testEnv) account { acc, _ := e.subscribedAccount(storedSub{status: "paused"}); return acc },
	}
	for name, setup := range histories {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc := setup(e)
			if got := e.productsOf(acc); got != `[]` {
				t.Errorf("products = %s, want []", got)
			}
		})
	}
}
