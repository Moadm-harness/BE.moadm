package app_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

type plansBody struct {
	Plans []struct {
		Prices []struct {
			Interval      string `json:"interval"`
			PaddlePriceID string `json:"paddlePriceId"`
		} `json:"prices"`
	} `json:"plans"`
}

func pricesOf(t *testing.T, r *response) map[string]string {
	t.Helper()
	expectStatus(t, r, http.StatusOK)
	var body plansBody
	r.decode(t, &body)
	if len(body.Plans) != 1 {
		t.Fatalf("plans = %s, want one plan", r.Body)
	}
	got := map[string]string{}
	for _, p := range body.Plans[0].Prices {
		got[p.Interval] = p.PaddlePriceID
	}
	return got
}

func TestSinglePrice_Plans_ListsOnlyTheSetPrice(t *testing.T) {
	cases := map[string]struct {
		mutate func(*app.Config)
		want   map[string]string
	}{
		"monthly_only": {func(c *app.Config) { c.PaddlePriceIDYearly = "" }, map[string]string{"month": testMonthlyPrice}},
		"yearly_only":  {func(c *app.Config) { c.PaddlePriceIDMonthly = "" }, map[string]string{"year": testYearlyPrice}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription()).variant("", tc.mutate)
			if got := pricesOf(t, e.do(http.MethodGet, "/v1/plans", "", nil)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("prices = %v, want %v", got, tc.want)
			}
		})
	}
}

// A monthly-only server has nothing to change to: the refusal is a 409, never a 500, and Paddle is not called.
func TestSinglePrice_ChangeInterval_NoOtherIntervalIs409(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, _ := e.subscribedAccount(storedSub{status: "active"})
	monthly := e.variant("", func(c *app.Config) { c.PaddlePriceIDYearly = "" })
	auth := bearer(acc.Token)

	expectError(t, monthly.do(http.MethodPatch, subscriptionPath, auth, `{"interval":"year"}`), http.StatusConflict, "SUBSCRIPTION_NOT_CHANGEABLE")
	expectError(t, monthly.do(http.MethodPatch, subscriptionPath, auth, `{"interval":"month"}`), http.StatusConflict, "SAME_INTERVAL")
	if calls := gw.Calls(); len(calls) != 0 {
		t.Errorf("Paddle calls = %v, want none", calls)
	}
	// The subscription itself is still served.
	r := monthly.do(http.MethodGet, subscriptionPath, auth, nil)
	expectStatus(t, r, http.StatusOK)
}
