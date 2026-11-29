package subscription_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAC07_SubscriptionCreatedWebhook(t *testing.T) {
	e := newEnv(t)
	e.addUser(t, "user-1")
	body := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))

	rec := e.sendSigned(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	sub := e.subscriptionOf(t, "user-1")
	if sub == nil {
		t.Fatal("subscription = null, want the created subscription")
	}
	if sub.Status != "active" || sub.Interval != "month" {
		t.Errorf("status, interval = %q, %q, want active, month", sub.Status, sub.Interval)
	}
	if sub.CurrentPeriodEnd == nil || *sub.CurrentPeriodEnd != "2026-12-29T00:00:00Z" {
		t.Errorf("currentPeriodEnd = %v, want 2026-12-29T00:00:00Z", sub.CurrentPeriodEnd)
	}
}

func TestAC12_SubscriptionCanceledWebhook(t *testing.T) {
	cases := map[string]string{
		"configured price": monthlyPrice,
		"unknown price":    "pri_unknown",
	}
	for name, canceledPrice := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.addUser(t, "user-1")
			created := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))
			if rec := e.sendSigned(t, created); rec.Code != http.StatusOK {
				t.Fatalf("created webhook = %d, want 200", rec.Code)
			}
			data := subData("sub_1", "user-1", "canceled", canceledPrice)
			data["current_billing_period"] = nil
			canceled := eventJSON("evt_2", "subscription.canceled", t0.Add(time.Hour), data)
			if rec := e.sendSigned(t, canceled); rec.Code != http.StatusOK {
				t.Fatalf("canceled webhook = %d, want 200", rec.Code)
			}

			sub := e.subscriptionOf(t, "user-1")
			if sub == nil || sub.Status != "canceled" {
				t.Errorf("subscription = %+v, want status canceled", sub)
			}
			if got := e.products(t, "user-1"); got != "[]" {
				t.Errorf("products = %s, want []", got)
			}
		})
	}
}

func TestEC06_WebhookInvalidSignature(t *testing.T) {
	body := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))
	sign := func(secret string, ts int64) string {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = fmt.Fprintf(mac, "%d:", ts)
		mac.Write(body)
		return fmt.Sprintf("ts=%d;h1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
	}
	cases := map[string]string{
		"missing header":    "",
		"malformed header":  "garbage",
		"wrong secret":      sign("other-secret", time.Now().Unix()),
		"timestamp too old": sign(webhookSecret, time.Now().Add(-5*time.Minute).Unix()),
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.addUser(t, "user-1")
			rec := e.postWebhook(body, header)

			expectError(t, rec, http.StatusUnauthorized, "INVALID_SIGNATURE")
			if n := e.count(t, "webhook_events"); n != 0 {
				t.Errorf("webhook_events = %d, want 0", n)
			}
			if n := e.count(t, "subscriptions"); n != 0 {
				t.Errorf("subscriptions = %d, want 0", n)
			}
		})
	}
}

func TestEC07_DuplicateEventID(t *testing.T) {
	e := newEnv(t)
	e.addUser(t, "user-1")
	first := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))
	if rec := e.sendSigned(t, first); rec.Code != http.StatusOK {
		t.Fatalf("first webhook = %d, want 200", rec.Code)
	}
	if e.count(t, "subscriptions") != 1 {
		t.Fatal("first webhook did not create the subscription row")
	}
	before := e.snapshot(t, "subscriptions")

	again := eventJSON("evt_1", "subscription.updated", t0.Add(time.Hour), subData("sub_1", "user-1", "past_due", monthlyPrice))
	rec := e.sendSigned(t, again)
	if rec.Code != http.StatusOK {
		t.Errorf("duplicate webhook = %d, want 200", rec.Code)
	}
	if after := e.snapshot(t, "subscriptions"); after != before {
		t.Errorf("subscriptions changed on duplicate event:\nbefore %s\nafter  %s", before, after)
	}
}

func TestEC08_OlderOccurredAt(t *testing.T) {
	t.Run("created arrives after updated", func(t *testing.T) {
		e := newEnv(t)
		e.addUser(t, "user-1")
		updated := eventJSON("evt_2", "subscription.updated", t0.Add(10*time.Second), subData("sub_1", "user-1", "past_due", monthlyPrice))
		created := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))
		for _, body := range [][]byte{updated, created} {
			if rec := e.sendSigned(t, body); rec.Code != http.StatusOK {
				t.Fatalf("webhook = %d, want 200", rec.Code)
			}
		}

		if sub := e.subscriptionOf(t, "user-1"); sub == nil || sub.Status != "past_due" {
			t.Errorf("subscription = %+v, want status past_due kept", sub)
		}
		if got := e.eventResult(t, "evt_1"); got != "stale" {
			t.Errorf("result of the older event = %q, want stale", got)
		}
	})

	t.Run("same occurred_at applies the later one", func(t *testing.T) {
		e := newEnv(t)
		e.addUser(t, "user-1")
		first := eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "active", monthlyPrice))
		second := eventJSON("evt_2", "subscription.updated", t0, subData("sub_1", "user-1", "past_due", monthlyPrice))
		for _, body := range [][]byte{first, second} {
			if rec := e.sendSigned(t, body); rec.Code != http.StatusOK {
				t.Fatalf("webhook = %d, want 200", rec.Code)
			}
		}

		if sub := e.subscriptionOf(t, "user-1"); sub == nil || sub.Status != "past_due" {
			t.Errorf("subscription = %+v, want status past_due", sub)
		}
	})
}

func TestEC09_WebhookOwnerNotFound(t *testing.T) {
	cases := map[string]func() map[string]any{
		"no custom_data": func() map[string]any { return subData("sub_1", "", "active", monthlyPrice) },
		"unknown user":   func() map[string]any { return subData("sub_1", "ghost", "active", monthlyPrice) },
		"user_id is not a string": func() map[string]any {
			d := subData("sub_1", "", "active", monthlyPrice)
			d["custom_data"] = map[string]any{"user_id": 42}
			return d
		},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.addUser(t, "user-1")
			rec := e.sendSigned(t, eventJSON("evt_1", "subscription.created", t0, data()))

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			if got := e.eventResult(t, "evt_1"); got != "unmatched" {
				t.Errorf("result = %q, want unmatched", got)
			}
			if n := e.count(t, "subscriptions"); n != 0 {
				t.Errorf("subscriptions = %d, want 0", n)
			}
		})
	}
}

func TestEC10_UnhandledEventType(t *testing.T) {
	e := newEnv(t)
	rec := e.sendSigned(t, eventJSON("evt_1", "transaction.completed", t0, map[string]any{"id": "txn_1", "status": "completed"}))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if got := e.eventResult(t, "evt_1"); got != "ignored" {
		t.Errorf("result = %q, want ignored", got)
	}
}

func TestEC20_WebhookInvalidPayload(t *testing.T) {
	build := func(drop string, set map[string]any) []byte {
		m := map[string]any{
			"event_id":    "evt_1",
			"event_type":  "subscription.created",
			"occurred_at": t0.Format(time.RFC3339),
			"data":        subData("sub_1", "user-1", "active", monthlyPrice),
		}
		delete(m, drop)
		for key, value := range set {
			m[key] = value
		}
		b, _ := json.Marshal(m)
		return b
	}
	badPeriod := subData("sub_1", "user-1", "active", monthlyPrice)
	badPeriod["current_billing_period"] = map[string]any{"starts_at": t0.Format(time.RFC3339), "ends_at": "soon"}

	cases := map[string][]byte{
		"not JSON":                []byte("not json"),
		"missing event_id":        build("event_id", nil),
		"missing event_type":      build("event_type", nil),
		"missing occurred_at":     build("occurred_at", nil),
		"bad occurred_at":         build("", map[string]any{"occurred_at": "yesterday"}),
		"empty subscription id":   build("", map[string]any{"data": subData("", "user-1", "active", monthlyPrice)}),
		"bad billing period time": build("", map[string]any{"data": badPeriod}),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.addUser(t, "user-1")
			expectError(t, e.sendSigned(t, body), http.StatusBadRequest, "INVALID_PAYLOAD")
		})
	}

	t.Run("body over 1MB with wrong signature", func(t *testing.T) {
		e := newEnv(t)
		body := []byte(`{"pad":"` + strings.Repeat("a", 1<<20) + `"}`)
		expectError(t, e.postWebhook(body, "ts=1;h1="+strings.Repeat("0", 64)), http.StatusBadRequest, "INVALID_PAYLOAD")
	})

	t.Run("unknown status is ignored", func(t *testing.T) {
		e := newEnv(t)
		e.addUser(t, "user-1")
		rec := e.sendSigned(t, eventJSON("evt_1", "subscription.created", t0, subData("sub_1", "user-1", "weird", monthlyPrice)))

		if rec.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", rec.Code)
		}
		if got := e.eventResult(t, "evt_1"); got != "ignored" {
			t.Errorf("result = %q, want ignored", got)
		}
		if n := e.count(t, "subscriptions"); n != 0 {
			t.Errorf("subscriptions = %d, want 0", n)
		}
	})
}
