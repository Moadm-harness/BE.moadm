package app_test

import (
	"net/http"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

// disabledEnv rebuilds the handler of e without the price IDs, which turns the subscription feature off and keeps payments on.
func disabledEnv(e *testEnv) *testEnv {
	e.t.Helper()
	return e.variant("", func(c *app.Config) { c.PaddlePriceIDMonthly, c.PaddlePriceIDYearly = "", "" })
}

func TestSubEC26_Disabled_SubscriptionRoutesAre503(t *testing.T) {
	gw := &fakeGateway{}
	e := newEnv(t, withPaddle(gw))
	acc, _ := e.subscribedAccount(storedSub{status: "active"})
	off := disabledEnv(e)
	body := paddleEvent("evt_off", "subscription.created", paddleStart, subscriptionData("sub_off", acc.ID, "active", testMonthlyPrice))
	before := off.tableSnapshot("subscriptions")

	calls := []struct {
		name    string
		method  string
		path    string
		jwt     bool
		body    any
		headers []string
	}{
		{"plans", http.MethodGet, "/v1/plans", false, nil, nil},
		{"get_subscription", http.MethodGet, subscriptionPath, true, nil, nil},
		{"change_interval", http.MethodPatch, subscriptionPath, true, map[string]string{"interval": "year"}, nil},
		{"schedule_cancellation", http.MethodPost, cancellationPath, true, nil, nil},
		{"remove_cancellation", http.MethodDelete, cancellationPath, true, nil, nil},
		{"get_entitlements", http.MethodGet, "/v1/entitlements", true, nil, nil},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			auth := ""
			if c.jwt {
				auth = bearer(acc.Token)
			}
			r := off.do(c.method, c.path, auth, c.body, c.headers...)
			expectError(t, r, http.StatusServiceUnavailable, "SUBSCRIPTION_DISABLED")
			if got := r.Header.Get("Retry-After"); got != "" {
				t.Errorf("Retry-After = %q, want empty for a disabled feature", got)
			}
			if c.jwt {
				expectError(t, off.do(c.method, c.path, "", c.body), http.StatusUnauthorized, "UNAUTHORIZED")
			}
		})
	}

	t.Run("signed_subscription_webhook_is_ignored", func(t *testing.T) {
		r := off.sendWebhook(body)
		if r.Code != http.StatusOK || string(r.Body) != "{}" {
			t.Errorf("webhook = %s, want 200 with body {}", r)
		}
	})

	if got := off.tableSnapshot("subscriptions"); got != before {
		t.Errorf("subscriptions changed:\nbefore %s\nafter  %s", before, got)
	}
	if n := off.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
		t.Errorf("subscription_webhook_events rows = %d, want 0", n)
	}
	if got := gw.Calls(); len(got) != 0 {
		t.Errorf("Paddle calls = %+v, want none", got)
	}
}

func TestSubEC26_Disabled_KitRoutesKeepDevResults(t *testing.T) {
	off := disabledEnv(newEnv(t, withSubscription()))
	acc := off.newAccountWithoutSubscription()
	auth := bearer(acc.Token)

	k := off.saveKit(acc, "mine", answersPy)
	expectStatus(t, off.do(http.MethodPut, "/v1/kits/"+k.KitID, auth, map[string]any{"name": "changed", "answers": answersGo}), http.StatusOK)
	c := off.connect(acc, k.KitID)
	if v := off.remoteKit(c.AccountKey, k.KitID); v.KitID != k.KitID {
		t.Errorf("remote kitId = %q, want %q", v.KitID, k.KitID)
	}
	expectError(t, off.remote(c.AccountKey, "00000000-0000-4000-8000-000000000000"), http.StatusNotFound, "KIT_NOT_FOUND")
	expectError(t, off.do(http.MethodPost, "/v1/kits", auth, `{"answers":`), http.StatusBadRequest, "INVALID_REQUEST")
	expectError(t, off.do(http.MethodPost, "/mcp", "", "{}"), http.StatusServiceUnavailable, "SAASINFO_DISABLED")
	if n := off.count(`SELECT COUNT(*) FROM subscriptions WHERE account_id = ?`, acc.ID); n != 0 {
		t.Errorf("subscriptions rows of the account = %d, want 0", n)
	}
}

func TestSubEC26_Disabled_NewHandlerNeedsNoPaddleSettings(t *testing.T) {
	e := newEnv(t, withSubscription())
	off := *e
	off.cfg.PaddleAPIKey, off.cfg.PaddleWebhookSecret = "", ""
	off.cfg.PaddlePriceIDMonthly, off.cfg.PaddlePriceIDYearly = "", ""
	off.opts.PaddleGateway = nil
	if msg, panicked := panicMessage(func() { off.h = app.NewHandler(off.cfg, off.db, off.opts) }); panicked {
		t.Fatalf("NewHandler panicked without Paddle settings: %s", msg)
	}
	expectError(t, off.do(http.MethodGet, "/v1/plans", "", nil), http.StatusServiceUnavailable, "SUBSCRIPTION_DISABLED")
}

func TestSubEC26_Disabled_PaymentOffWebhookIsPaymentDisabled(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc := e.newAccountWithoutSubscription()
	off := e.variant("", func(c *app.Config) {
		c.PaddleWebhookSecret = ""
		c.PaddlePriceIDMonthly, c.PaddlePriceIDYearly = "", ""
	})
	body := paddleEvent("evt_off", "subscription.created", paddleStart, subscriptionData("sub_off", acc.ID, "active", testMonthlyPrice))
	expectPaymentDisabled(t, off.sendWebhook(body))
	if n := off.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
		t.Errorf("subscription_webhook_events rows = %d, want 0", n)
	}
	if n := off.count(`SELECT COUNT(*) FROM subscriptions`); n != 0 {
		t.Errorf("subscriptions rows = %d, want 0", n)
	}
}
