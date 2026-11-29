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

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const hookKey = "unit-test-hook-key-7f2c"

func sign(secret string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d:", at.Unix())
	mac.Write(body)
	return fmt.Sprintf("ts=%d;h1=%s", at.Unix(), hex.EncodeToString(mac.Sum(nil)))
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
  "occurred_at": "2026-05-01T00:00:05.123456Z",
  "notification_id": "ntf_1",
  "data": {
    "id": "sub_1",
    "status": "active",
    "customer_id": "ctm_1",
    "created_at": "2026-05-01T00:00:00Z",
    "updated_at": "2026-05-01T00:00:01Z",
    "current_billing_period": {"starts_at": "2026-05-01T00:00:00Z", "ends_at": "2026-06-01T00:00:00Z"},
    "scheduled_change": {"action": "cancel", "effective_at": "2026-06-01T00:00:00Z", "resume_at": null},
    "items": [{"status": "active", "quantity": 1, "price": {"id": "pri_month", "product_id": "pro_1"}}],
    "custom_data": {"account_id": "8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b"}
  }
}`

func eventWith(eventType, occurredAt, data string) []byte {
	return []byte(`{"event_id":"evt_x","event_type":"` + eventType + `","occurred_at":"` + occurredAt + `","data":` + data + `}`)
}

func TestSubEC06_WebhookVerifier_RejectsBadSignature(t *testing.T) {
	body := []byte(createdEvent)
	now := time.Now()
	cases := []struct {
		name    string
		header  string
		wantErr bool
	}{
		{"valid_signature", sign(hookKey, now, body), false},
		{"missing_header", "", true},
		{"malformed_header", "not-a-signature", true},
		{"wrong_secret", sign("another-hook-key", now, body), true},
		{"signed_with_empty_key", sign("", now, body), true},
		{"timestamp_too_old", sign(hookKey, now.Add(-5*time.Minute), body), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/paddle", bytes.NewReader(body))
			if tc.header != "" {
				req.Header.Set("Paddle-Signature", tc.header)
			}
			err := paddle.NewWebhookVerifier(hookKey).Verify(req)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Verify = %v, want nil", err)
				}
				if rest, _ := io.ReadAll(req.Body); !bytes.Equal(rest, body) {
					t.Error("r.Body was not refilled after Verify")
				}
				return
			}
			if !errors.Is(err, paddle.ErrInvalidSignature) {
				t.Errorf("Verify = %v, want ErrInvalidSignature", err)
			}
		})
	}
}

func TestSubAC07_DecodeEvent_SubscriptionCreated(t *testing.T) {
	ev, err := paddle.DecodeEvent([]byte(createdEvent))
	if err != nil {
		t.Fatalf("DecodeEvent: %v", err)
	}
	if ev.ID != "evt_1" || ev.Type != "subscription.created" || !ev.OccurredAt.Equal(mustTime(t, "2026-05-01T00:00:05.123456Z")) {
		t.Errorf("event = %q %q %v, want evt_1 subscription.created 2026-05-01T00:00:05.123456Z", ev.ID, ev.Type, ev.OccurredAt)
	}
	s := ev.Subscription
	if s == nil {
		t.Fatal("Subscription = nil, want the decoded subscription")
	}
	if s.ID != "sub_1" || s.CustomerID != "ctm_1" || s.Status != "active" || s.AccountID != "8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b" {
		t.Errorf("subscription = %+v, want sub_1 ctm_1 active and the custom_data account_id", *s)
	}
	if len(s.PriceIDs) != 1 || s.PriceIDs[0] != "pri_month" {
		t.Errorf("PriceIDs = %v, want [pri_month]", s.PriceIDs)
	}
	if s.CurrentPeriodStart == nil || !s.CurrentPeriodStart.Equal(mustTime(t, "2026-05-01T00:00:00Z")) ||
		s.CurrentPeriodEnd == nil || !s.CurrentPeriodEnd.Equal(mustTime(t, "2026-06-01T00:00:00Z")) {
		t.Errorf("period = %v - %v, want 2026-05-01 - 2026-06-01", s.CurrentPeriodStart, s.CurrentPeriodEnd)
	}
	if s.ScheduledChange == nil || s.ScheduledChange.Action != "cancel" || !s.ScheduledChange.EffectiveAt.Equal(mustTime(t, "2026-06-01T00:00:00Z")) {
		t.Errorf("ScheduledChange = %+v, want cancel at 2026-06-01", s.ScheduledChange)
	}
	if !s.CreatedAt.Equal(mustTime(t, "2026-05-01T00:00:00Z")) {
		t.Errorf("CreatedAt = %v, want 2026-05-01T00:00:00Z", s.CreatedAt)
	}

	instant := time.Date(2026, 5, 1, 0, 0, 5, 0, time.UTC)
	formats := []struct {
		name, value string
		want        time.Time
	}{
		{"no_fraction", "2026-05-01T00:00:05Z", instant},
		{"3_digits", "2026-05-01T00:00:05.123Z", instant.Add(123 * time.Millisecond)},
		{"6_digits", "2026-05-01T00:00:05.123456Z", instant.Add(123456 * time.Microsecond)},
		{"9_digits", "2026-05-01T00:00:05.123456789Z", instant.Add(123456789 * time.Nanosecond)},
		{"zero_offset", "2026-05-01T00:00:05.5+00:00", instant.Add(500 * time.Millisecond)},
		{"plus_9_offset", "2026-05-01T09:00:05.25+09:00", instant.Add(250 * time.Millisecond)},
	}
	for _, f := range formats {
		t.Run("occurred_at_"+f.name, func(t *testing.T) {
			ev, err := paddle.DecodeEvent(eventWith("transaction.completed", f.value, `{}`))
			if err != nil {
				t.Fatalf("DecodeEvent: %v", err)
			}
			if !ev.OccurredAt.Equal(f.want) || ev.OccurredAt.Location() != time.UTC {
				t.Errorf("OccurredAt = %v (%v), want %v in UTC", ev.OccurredAt, ev.OccurredAt.Location(), f.want)
			}
		})
	}
}

func TestSubAC12_DecodeEvent_NullPeriodAndScheduledChange(t *testing.T) {
	body := eventWith("subscription.canceled", "2026-05-02T00:00:00Z",
		`{"id":"sub_1","status":"canceled","customer_id":"ctm_1","created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-02T00:00:00Z",
		"current_billing_period":null,"scheduled_change":null,"items":[{"price":{"id":"pri_month"}}],"custom_data":null}`)
	ev, err := paddle.DecodeEvent(body)
	if err != nil {
		t.Fatalf("DecodeEvent: %v", err)
	}
	if ev.Subscription == nil || ev.Subscription.Status != "canceled" {
		t.Fatalf("Subscription = %+v, want status canceled", ev.Subscription)
	}
	s := ev.Subscription
	if s.CurrentPeriodStart != nil || s.CurrentPeriodEnd != nil || s.ScheduledChange != nil {
		t.Errorf("period = %v - %v, scheduled = %+v, want all nil", s.CurrentPeriodStart, s.CurrentPeriodEnd, s.ScheduledChange)
	}
}

func TestSubEC09_DecodeEvent_AccountIDMissingOrNotString(t *testing.T) {
	cases := map[string]string{
		"custom_data_null":         `null`,
		"account_id_missing":       `{}`,
		"account_id_is_not_string": `{"account_id": 42}`,
	}
	for name, customData := range cases {
		t.Run(name, func(t *testing.T) {
			body := eventWith("subscription.created", "2026-05-01T00:00:00Z",
				`{"id":"sub_9","status":"active","customer_id":"ctm_9","created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-01T00:00:00Z",
				"items":[{"price":{"id":"pri_month"}}],"custom_data":`+customData+`}`)
			ev, err := paddle.DecodeEvent(body)
			if err != nil {
				t.Fatalf("DecodeEvent: %v, want no error", err)
			}
			if ev.Subscription == nil || ev.Subscription.ID != "sub_9" {
				t.Fatalf("Subscription = %+v, want sub_9", ev.Subscription)
			}
			if ev.Subscription.AccountID != "" {
				t.Errorf("AccountID = %q, want empty", ev.Subscription.AccountID)
			}
		})
	}
}

func TestSubEC10_DecodeEvent_NonSubscriptionEventHasNoSubscription(t *testing.T) {
	ev, err := paddle.DecodeEvent(eventWith("transaction.completed", "2026-05-01T00:00:00Z", `{"id":"txn_1","status":"completed"}`))
	if err != nil {
		t.Fatalf("DecodeEvent: %v, want no error", err)
	}
	if ev.ID != "evt_x" || ev.Type != "transaction.completed" {
		t.Errorf("event = %q %q, want evt_x transaction.completed", ev.ID, ev.Type)
	}
	if ev.Subscription != nil {
		t.Errorf("Subscription = %+v, want nil", ev.Subscription)
	}
}

func TestSubEC20_DecodeEvent_RejectsInvalidPayload(t *testing.T) {
	const data = `{"id":"sub_1","status":"active","customer_id":"ctm_1","created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-01T00:00:00Z","items":[{"price":{"id":"pri_month"}}]}`
	cases := map[string]string{
		"not_json":                  `not json`,
		"missing_event_id":          `{"event_type":"subscription.created","occurred_at":"2026-05-01T00:00:00Z","data":` + data + `}`,
		"missing_event_type":        `{"event_id":"evt_1","occurred_at":"2026-05-01T00:00:00Z","data":` + data + `}`,
		"missing_occurred_at":       `{"event_id":"evt_1","event_type":"subscription.created","data":` + data + `}`,
		"bad_occurred_at":           `{"event_id":"evt_1","event_type":"subscription.created","occurred_at":"yesterday","data":` + data + `}`,
		"empty_subscription_id":     string(eventWith("subscription.created", "2026-05-01T00:00:00Z", `{"id":"","status":"active"}`)),
		"bad_created_at":            string(eventWith("subscription.created", "2026-05-01T00:00:00Z", `{"id":"sub_1","status":"active","created_at":"last week"}`)),
		"bad_billing_period_time":   string(eventWith("subscription.updated", "2026-05-01T00:00:00Z", `{"id":"sub_1","status":"active","current_billing_period":{"starts_at":"2026-05-01T00:00:00Z","ends_at":"soon"}}`)),
		"bad_scheduled_change_time": string(eventWith("subscription.updated", "2026-05-01T00:00:00Z", `{"id":"sub_1","status":"active","scheduled_change":{"action":"cancel","effective_at":"later"}}`)),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := paddle.DecodeEvent([]byte(body)); !errors.Is(err, paddle.ErrInvalidPayload) {
				t.Errorf("DecodeEvent = %v, want ErrInvalidPayload", err)
			}
		})
	}
}
