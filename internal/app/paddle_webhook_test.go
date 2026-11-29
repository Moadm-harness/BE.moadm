package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const failSubscriptionInsert = `CREATE TRIGGER test_fail_subscription_insert BEFORE INSERT ON subscriptions
	BEGIN SELECT RAISE(ABORT, 'test failure'); END`

func expectWebhookOK(t *testing.T, r *response) {
	t.Helper()
	if r.Code != http.StatusOK {
		t.Errorf("webhook = %s, want 200", r)
	}
}

func TestSubAC07_Webhook_CreatedStoresSubscription(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc := e.newAccountWithoutSubscription()
	r := e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice)))
	if r.Code != http.StatusOK || string(r.Body) != "{}" {
		t.Fatalf("webhook = %s, want 200 with body {}", r)
	}
	sub := e.subscriptionOf(acc)
	if sub == nil {
		t.Fatal("subscription = null, want the created subscription")
	}
	if sub.Status != "active" || sub.PlanCode != "pro" || sub.Interval != "month" {
		t.Errorf("subscription = %+v, want active pro month", sub)
	}
	if sub.CurrentPeriodEnd == nil || *sub.CurrentPeriodEnd != effectiveAtText {
		t.Errorf("currentPeriodEnd = %v, want %s", sub.CurrentPeriodEnd, effectiveAtText)
	}
	if c := sub.change(t); c != nil {
		t.Errorf("scheduledChange = %+v, want null", c)
	}
}

func TestSubAC12_Webhook_CanceledEndsEntitlement(t *testing.T) {
	for name, canceledPrice := range map[string]string{"configured_price": testMonthlyPrice, "unknown_price": "pri_unknown"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc := e.newAccountWithoutSubscription()
			expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))))
			data := subscriptionData("sub_1", acc.ID, "canceled", canceledPrice)
			data["current_billing_period"] = nil
			expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_2", "subscription.canceled", paddleStart.Add(time.Hour), data)))

			sub := e.subscriptionOf(acc)
			if sub == nil || sub.Status != "canceled" {
				t.Fatalf("subscription = %+v, want status canceled", sub)
			}
			if sub.PlanCode != "pro" || sub.Interval != "month" || sub.CurrentPeriodEnd != nil {
				t.Errorf("subscription = %+v, want the stored pro month plan and currentPeriodEnd null", sub)
			}
			if got := e.productsOf(acc); got != `[]` {
				t.Errorf("products = %s, want []", got)
			}
		})
	}
}

func TestSubEC06_Webhook_BadSignatureIs401(t *testing.T) {
	now := startTime
	cases := map[string]func(body []byte) string{
		"missing_header":        func([]byte) string { return "" },
		"malformed_header":      func([]byte) string { return "garbage" },
		"wrong_secret":          func(b []byte) string { return paddletest.Sign("another-hook-key", now, b) },
		"signed_with_empty_key": func(b []byte) string { return paddletest.Sign("", now, b) },
		"timestamp_too_old":     func(b []byte) string { return paddletest.Sign(testPaddleWebhookSecret, now.Add(-6*time.Minute), b) },
		"timestamp_too_new":     func(b []byte) string { return paddletest.Sign(testPaddleWebhookSecret, now.Add(6*time.Minute), b) },
	}
	for name, signature := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc := e.newAccountWithoutSubscription()
			body := paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))
			expectError(t, e.webhookResponse(body, signature(body)), http.StatusUnauthorized, "INVALID_SIGNATURE")
			if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
				t.Errorf("subscription_webhook_events rows = %d, want 0", n)
			}
			if n := e.count(`SELECT COUNT(*) FROM subscriptions`); n != 0 {
				t.Errorf("subscriptions rows = %d, want 0", n)
			}
		})
	}
	t.Run("timestamp_within_5_minutes_is_accepted", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		body := paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))
		expectWebhookOK(t, e.webhookResponse(body, paddletest.Sign(testPaddleWebhookSecret, now.Add(-4*time.Minute), body)))
		if got := e.eventResult("evt_1"); got != "processed" {
			t.Errorf("result = %q, want processed", got)
		}
	})
}

func TestSubEC06_Logs_NoPaddleSecrets(t *testing.T) {
	logs := &syncBuffer{}
	gw := &fakeGateway{}
	e := newEnv(t, withLogs(logs), withPaddle(gw))
	acc := e.newAccountWithoutSubscription()
	const marker = "ctm_logmarker_5e1d"
	data := subscriptionData("sub_log", acc.ID, "active", testMonthlyPrice)
	data["customer_id"] = marker
	created := paddleEvent("evt_log_1", "subscription.created", paddleStart, data)
	createdSig := paddletest.Sign(testPaddleWebhookSecret, e.clock.Now(), created)
	badData := subscriptionData("", acc.ID, "active", testMonthlyPrice)
	badData["customer_id"] = marker
	badJSON := paddleEvent("evt_log_bad", "subscription.created", paddleStart, badData)
	badJSONSig := paddletest.Sign(testPaddleWebhookSecret, e.clock.Now(), badJSON)
	big := []byte(`{"pad":"` + marker + strings.Repeat("a", 1<<20) + `"}`)
	bigSig := paddletest.Sign(testPaddleWebhookSecret, e.clock.Now(), big)

	steps := []struct {
		name   string
		status int
		run    func() *response
	}{
		{"plans", http.StatusOK, func() *response { return e.do(http.MethodGet, "/v1/plans", "", nil) }},
		{"signed_webhook", http.StatusOK, func() *response { return e.webhookResponse(created, createdSig) }},
		{"unsigned_webhook", http.StatusUnauthorized, func() *response { return e.webhookResponse(created, "") }},
		{"webhook_invalid_subscription", http.StatusBadRequest, func() *response { return e.webhookResponse(badJSON, badJSONSig) }},
		{"webhook_over_1MB", http.StatusRequestEntityTooLarge, func() *response { return e.webhookResponse(big, bigSig) }},
		{"webhook_internal_error", http.StatusInternalServerError, func() *response {
			e.exec(failSubscriptionInsert)
			defer e.exec(`DROP TRIGGER IF EXISTS test_fail_subscription_insert`)
			other := subscriptionData("sub_log_2", acc.ID, "active", testMonthlyPrice)
			other["customer_id"] = marker
			return e.sendWebhook(paddleEvent("evt_log_2", "subscription.created", paddleStart, other))
		}},
		{"cancel_paddle_failure", http.StatusBadGateway, func() *response {
			gw.reply(paddle.Snapshot{}, fmt.Errorf("%w: fake failure", paddle.ErrProvider))
			return e.do(http.MethodPost, cancellationPath, bearer(acc.Token), nil)
		}},
	}
	for _, s := range steps {
		if r := s.run(); r.Code != s.status {
			t.Errorf("%s = %s, want %d", s.name, r, s.status)
		}
	}

	out := logs.String()
	if !strings.Contains(out, webhookPath) {
		t.Fatalf("access log has no webhook path; log = %q", out)
	}
	secrets := map[string]string{
		"paddle_api_key":      testPaddleAPIKey,
		"webhook_secret":      testPaddleWebhookSecret,
		"signature":           createdSig,
		"signature_bad_data":  badJSONSig,
		"signature_over_1MB":  bigSig,
		"webhook_body_marker": marker,
	}
	for name, secret := range secrets {
		if strings.Contains(out, secret) {
			t.Errorf("log contains the %s", name)
		}
	}
}

func TestSubEC07_Webhook_RepeatedEventIsNotReapplied(t *testing.T) {
	t.Run("same_event_id", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))))
		before := e.tableSnapshot("subscriptions")
		if before == "" {
			t.Fatal("the first webhook stored no subscription row")
		}
		again := paddleEvent("evt_1", "subscription.updated", paddleStart.Add(time.Hour), subscriptionData("sub_1", acc.ID, "past_due", testMonthlyPrice))
		expectWebhookOK(t, e.sendWebhook(again))
		if after := e.tableSnapshot("subscriptions"); after != before {
			t.Errorf("subscriptions changed on a repeated event:\nbefore %s\nafter  %s", before, after)
		}
		if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 1 {
			t.Errorf("subscription_webhook_events rows = %d, want 1", n)
		}
		if got := e.eventResult("evt_1"); got != "processed" {
			t.Errorf("result = %q, want processed (the first result is kept)", got)
		}
	})
	t.Run("event_rolled_back_by_500_is_processed_on_retry", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		body := paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))
		e.exec(failSubscriptionInsert)
		expectError(t, e.sendWebhook(body), http.StatusInternalServerError, "INTERNAL_ERROR")
		if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
			t.Errorf("subscription_webhook_events rows after 500 = %d, want 0 (rolled back)", n)
		}
		e.exec(`DROP TRIGGER test_fail_subscription_insert`)
		expectWebhookOK(t, e.sendWebhook(body))
		if got := e.eventResult("evt_1"); got != "processed" {
			t.Errorf("result after retry = %q, want processed", got)
		}
		if sub := e.subscriptionOf(acc); sub == nil || sub.Status != "active" {
			t.Errorf("subscription = %+v, want active", sub)
		}
	})
}

func TestSubEC08_Webhook_OlderEventDoesNotOverwrite(t *testing.T) {
	t.Run("created_arrives_after_updated", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_2", "subscription.updated", paddleStart.Add(10*time.Second), subscriptionData("sub_1", acc.ID, "past_due", testMonthlyPrice))))
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))))
		if sub := e.subscriptionOf(acc); sub == nil || sub.Status != "past_due" {
			t.Errorf("subscription = %+v, want status past_due kept", sub)
		}
		if got := e.eventResult("evt_1"); got != "stale" {
			t.Errorf("result of the older event = %q, want stale", got)
		}
	})
	t.Run("same_occurred_at_applies_the_later_event", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", acc.ID, "active", testMonthlyPrice))))
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_2", "subscription.updated", paddleStart, subscriptionData("sub_1", acc.ID, "past_due", testMonthlyPrice))))
		if sub := e.subscriptionOf(acc); sub == nil || sub.Status != "past_due" {
			t.Errorf("subscription = %+v, want status past_due", sub)
		}
	})
}

func TestSubEC09_Webhook_OwnerNotFoundIsUnmatched(t *testing.T) {
	cases := map[string]func() map[string]any{
		"no_custom_data":  func() map[string]any { return subscriptionData("sub_1", "", "active", testMonthlyPrice) },
		"unknown_account": func() map[string]any { return subscriptionData("sub_1", missingKitID, "active", testMonthlyPrice) },
		"account_id_is_not_a_string": func() map[string]any {
			d := subscriptionData("sub_1", "", "active", testMonthlyPrice)
			d["custom_data"] = map[string]any{"account_id": 42}
			return d
		},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			e.newAccountWithoutSubscription()
			expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "subscription.created", paddleStart, data())))
			if got := e.eventResult("evt_1"); got != "unmatched" {
				t.Errorf("result = %q, want unmatched", got)
			}
			if n := e.count(`SELECT COUNT(*) FROM subscriptions`); n != 0 {
				t.Errorf("subscriptions rows = %d, want 0", n)
			}
		})
	}
}

func TestSubEC10_Webhook_UnhandledEventIsIgnored(t *testing.T) {
	t.Run("other_event_type", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		e.newAccountWithoutSubscription()
		expectWebhookOK(t, e.sendWebhook(paddleEvent("evt_1", "customer.created", paddleStart, map[string]any{"id": "ctm_1"})))
		if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
			t.Errorf("subscription_webhook_events rows = %d, want 0", n)
		}
		if n := e.count(`SELECT COUNT(*) FROM subscriptions`); n != 0 {
			t.Errorf("subscriptions rows = %d, want 0", n)
		}
	})
	cases := map[string]func(accountID string) []byte{
		"unknown_status": func(id string) []byte {
			return paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", id, "weird", testMonthlyPrice))
		},
		"new_subscription_with_unknown_price": func(id string) []byte {
			return paddleEvent("evt_1", "subscription.created", paddleStart, subscriptionData("sub_1", id, "active", "pri_unknown"))
		},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc := e.newAccountWithoutSubscription()
			expectWebhookOK(t, e.sendWebhook(body(acc.ID)))
			if got := e.eventResult("evt_1"); got != "ignored" {
				t.Errorf("result = %q, want ignored", got)
			}
			if n := e.count(`SELECT COUNT(*) FROM subscriptions`); n != 0 {
				t.Errorf("subscriptions rows = %d, want 0", n)
			}
		})
	}
}

func TestSubEC20_Webhook_InvalidPayloadIs400(t *testing.T) {
	build := func(drop string, set map[string]any) []byte {
		m := map[string]any{
			"event_id":    "evt_1",
			"event_type":  "subscription.created",
			"occurred_at": paddleStart.Format(time.RFC3339),
			"data":        subscriptionData("sub_1", "", "active", testMonthlyPrice),
		}
		delete(m, drop)
		for k, v := range set {
			m[k] = v
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return b
	}
	withData := func(key string, value any) []byte {
		d := subscriptionData("sub_1", "", "active", testMonthlyPrice)
		d[key] = value
		return build("", map[string]any{"data": d})
	}
	cases := map[string][]byte{
		"missing_event_id":          build("event_id", nil),
		"missing_occurred_at":       build("occurred_at", nil),
		"bad_occurred_at":           build("", map[string]any{"occurred_at": "yesterday"}),
		"empty_subscription_id":     withData("id", ""),
		"bad_created_at":            withData("created_at", "last week"),
		"bad_billing_period_time":   withData("current_billing_period", map[string]any{"starts_at": paddleStart.Format(time.RFC3339), "ends_at": "soon"}),
		"bad_scheduled_change_time": withData("scheduled_change", map[string]any{"action": "cancel", "effective_at": "later"}),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			expectError(t, e.sendWebhook(body), http.StatusBadRequest, "INVALID_PAYLOAD")
			if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
				t.Errorf("subscription_webhook_events rows = %d, want 0", n)
			}
		})
	}
	for name, body := range map[string][]byte{"not_json": []byte("not json"), "missing_event_type": build("event_type", nil)} {
		t.Run(name+"_is_ignored", func(t *testing.T) {
			e := newEnv(t, withSubscription())
			expectWebhookOK(t, e.sendWebhook(body))
			if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
				t.Errorf("subscription_webhook_events rows = %d, want 0", n)
			}
		})
	}
	t.Run("body_over_1MB", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		big := []byte(`{"pad":"` + strings.Repeat("a", 1<<20) + `"}`)
		expectError(t, e.sendWebhook(big), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		expectError(t, e.webhookResponse(big, "ts=1;h1="+strings.Repeat("0", 64)), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		if n := e.count(`SELECT COUNT(*) FROM subscription_webhook_events`); n != 0 {
			t.Errorf("subscription_webhook_events rows = %d, want 0", n)
		}
	})
}
