package paddle_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

const webhookSecret = "test-webhook-secret"

func signature(secret string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d:", ts)
	mac.Write(body)
	return fmt.Sprintf("ts=%d;h1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("parse %q: %v", value, err)
	}
	return parsed
}

const createdEvent = `{
  "event_id": "evt_1",
  "event_type": "subscription.created",
  "occurred_at": "2026-11-29T00:00:05.123456Z",
  "notification_id": "ntf_1",
  "data": {
    "id": "sub_1",
    "status": "active",
    "customer_id": "ctm_1",
    "created_at": "2026-11-29T00:00:00Z",
    "updated_at": "2026-11-29T00:00:01Z",
    "current_billing_period": {"starts_at": "2026-11-29T00:00:00Z", "ends_at": "2026-12-29T00:00:00Z"},
    "scheduled_change": {"action": "cancel", "effective_at": "2026-12-29T00:00:00Z", "resume_at": null},
    "items": [{"status": "active", "quantity": 1, "price": {"id": "pri_month", "product_id": "pro_1"}}],
    "custom_data": {"user_id": "user-1"}
  }
}`

func TestEC06_WebhookVerifierRejectsBadSignature(t *testing.T) {
	body := []byte(createdEvent)
	now := time.Now().Unix()
	cases := []struct {
		name    string
		header  string
		wantErr bool
	}{
		{"valid signature", signature(webhookSecret, now, body), false},
		{"missing header", "", true},
		{"malformed header", "not-a-signature", true},
		{"wrong secret", signature("other-secret", now, body), true},
		{"timestamp too old", signature(webhookSecret, now-300, body), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/paddle", bytes.NewReader(body))
			if tc.header != "" {
				req.Header.Set("Paddle-Signature", tc.header)
			}
			err := paddle.NewWebhookVerifier(webhookSecret).Verify(req)

			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Verify = %v, want nil", err)
				}
				rest, _ := io.ReadAll(req.Body)
				if !bytes.Equal(rest, body) {
					t.Error("body was not refilled after Verify")
				}
				return
			}
			if !errors.Is(err, paddle.ErrInvalidSignature) {
				t.Errorf("Verify = %v, want ErrInvalidSignature", err)
			}
		})
	}
}

func TestAC07_DecodeSubscriptionEvent(t *testing.T) {
	ev, err := paddle.DecodeEvent([]byte(createdEvent))
	if err != nil {
		t.Fatalf("DecodeEvent: %v", err)
	}
	if ev.ID != "evt_1" || ev.Type != "subscription.created" {
		t.Errorf("event = %q %q, want evt_1 subscription.created", ev.ID, ev.Type)
	}
	if !ev.OccurredAt.Equal(mustTime(t, "2026-11-29T00:00:05.123456Z")) {
		t.Errorf("OccurredAt = %v", ev.OccurredAt)
	}
	s := ev.Subscription
	if s == nil {
		t.Fatal("Subscription = nil, want the decoded subscription")
	}
	if s.ID != "sub_1" || s.CustomerID != "ctm_1" || s.Status != "active" || s.CustomUserID != "user-1" {
		t.Errorf("subscription = %+v", *s)
	}
	if len(s.PriceIDs) != 1 || s.PriceIDs[0] != "pri_month" {
		t.Errorf("PriceIDs = %v, want [pri_month]", s.PriceIDs)
	}
	if s.CurrentPeriodEnd == nil || !s.CurrentPeriodEnd.Equal(mustTime(t, "2026-12-29T00:00:00Z")) {
		t.Errorf("CurrentPeriodEnd = %v", s.CurrentPeriodEnd)
	}
	if s.ScheduledChange == nil || s.ScheduledChange.Action != "cancel" || !s.ScheduledChange.EffectiveAt.Equal(mustTime(t, "2026-12-29T00:00:00Z")) {
		t.Errorf("ScheduledChange = %+v", s.ScheduledChange)
	}
	if !s.CreatedAt.Equal(mustTime(t, "2026-11-29T00:00:00Z")) {
		t.Errorf("CreatedAt = %v", s.CreatedAt)
	}

	t.Run("null period and scheduled change", func(t *testing.T) {
		body := []byte(`{"event_id":"evt_2","event_type":"subscription.canceled","occurred_at":"2026-11-29T00:00:00Z",
			"data":{"id":"sub_1","status":"canceled","customer_id":"ctm_1","created_at":"2026-11-29T00:00:00Z","updated_at":"2026-11-29T00:00:00Z",
			"current_billing_period":null,"scheduled_change":null,"items":[{"price":{"id":"pri_month"}}],"custom_data":null}}`)
		ev, err := paddle.DecodeEvent(body)
		if err != nil {
			t.Fatalf("DecodeEvent: %v", err)
		}
		if ev.Subscription == nil {
			t.Fatal("Subscription = nil")
		}
		if ev.Subscription.Status != "canceled" {
			t.Errorf("Status = %q, want canceled", ev.Subscription.Status)
		}
		if ev.Subscription.CurrentPeriodEnd != nil || ev.Subscription.ScheduledChange != nil {
			t.Errorf("period end = %v, scheduled = %v, want both nil", ev.Subscription.CurrentPeriodEnd, ev.Subscription.ScheduledChange)
		}
	})
}

func TestEC09_DecodeEventWithoutCustomUserID(t *testing.T) {
	for name, customData := range map[string]string{
		"custom_data null":      `null`,
		"user_id missing":       `{}`,
		"user_id is not string": `{"user_id": 42}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"event_id":"evt_3","event_type":"subscription.created","occurred_at":"2026-11-29T00:00:00Z",
				"data":{"id":"sub_9","status":"active","customer_id":"ctm_9","created_at":"2026-11-29T00:00:00Z","updated_at":"2026-11-29T00:00:00Z",
				"items":[{"price":{"id":"pri_month"}}],"custom_data":` + customData + `}}`)
			ev, err := paddle.DecodeEvent(body)
			if err != nil {
				t.Fatalf("DecodeEvent: %v, want no error", err)
			}
			if ev.Subscription == nil || ev.Subscription.ID != "sub_9" {
				t.Fatalf("Subscription = %+v, want sub_9", ev.Subscription)
			}
			if ev.Subscription.CustomUserID != "" {
				t.Errorf("CustomUserID = %q, want empty", ev.Subscription.CustomUserID)
			}
		})
	}
}

func TestEC10_DecodeNonSubscriptionEvent(t *testing.T) {
	body := []byte(`{"event_id":"evt_4","event_type":"transaction.completed","occurred_at":"2026-11-29T00:00:00Z","data":{"id":"txn_1","status":"completed"}}`)
	ev, err := paddle.DecodeEvent(body)
	if err != nil {
		t.Fatalf("DecodeEvent: %v, want no error", err)
	}
	if ev.ID != "evt_4" || ev.Type != "transaction.completed" {
		t.Errorf("event = %q %q, want evt_4 transaction.completed", ev.ID, ev.Type)
	}
	if ev.Subscription != nil {
		t.Errorf("Subscription = %+v, want nil", ev.Subscription)
	}
}

func TestEC20_DecodeEventRejectsInvalidPayload(t *testing.T) {
	const data = `{"id":"sub_1","status":"active","customer_id":"ctm_1","created_at":"2026-11-29T00:00:00Z","updated_at":"2026-11-29T00:00:00Z","items":[{"price":{"id":"pri_month"}}]}`
	cases := map[string]string{
		"not JSON":                  `not json`,
		"missing event_id":          `{"event_type":"subscription.created","occurred_at":"2026-11-29T00:00:00Z","data":` + data + `}`,
		"missing event_type":        `{"event_id":"evt_1","occurred_at":"2026-11-29T00:00:00Z","data":` + data + `}`,
		"missing occurred_at":       `{"event_id":"evt_1","event_type":"subscription.created","data":` + data + `}`,
		"bad occurred_at":           `{"event_id":"evt_1","event_type":"subscription.created","occurred_at":"yesterday","data":` + data + `}`,
		"empty subscription id":     `{"event_id":"evt_1","event_type":"subscription.created","occurred_at":"2026-11-29T00:00:00Z","data":{"id":"","status":"active"}}`,
		"bad billing period time":   `{"event_id":"evt_1","event_type":"subscription.updated","occurred_at":"2026-11-29T00:00:00Z","data":{"id":"sub_1","status":"active","current_billing_period":{"starts_at":"2026-11-29T00:00:00Z","ends_at":"soon"}}}`,
		"bad scheduled change time": `{"event_id":"evt_1","event_type":"subscription.updated","occurred_at":"2026-11-29T00:00:00Z","data":{"id":"sub_1","status":"active","scheduled_change":{"action":"cancel","effective_at":"later"}}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := paddle.DecodeEvent([]byte(body))
			if !errors.Is(err, paddle.ErrInvalidPayload) {
				t.Errorf("DecodeEvent = %v, want ErrInvalidPayload", err)
			}
		})
	}
}
