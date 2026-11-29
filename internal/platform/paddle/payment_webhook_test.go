package paddle_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const webhookSecret = "pdl_ntfset_test_secret_0123456789abcdef"

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

var webhookNow = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func newVerifier(t *testing.T) *paddle.WebhookVerifier {
	t.Helper()
	v, err := paddle.NewWebhookVerifier(webhookSecret, fixedClock{now: webhookNow})
	if err != nil {
		t.Fatalf("NewWebhookVerifier: %v", err)
	}
	return v
}

func TestNewWebhookVerifier_RejectsEmptySecret(t *testing.T) {
	if _, err := paddle.NewWebhookVerifier("", fixedClock{now: webhookNow}); err == nil {
		t.Error("NewWebhookVerifier accepted an empty secret")
	}
}

func TestParseWebhook_ValidSignature(t *testing.T) {
	v := newVerifier(t)
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	ev, err := v.ParseWebhook(paddletest.Sign(webhookSecret, webhookNow, body), body)
	if err != nil {
		t.Fatalf("ParseWebhook error = %v", err)
	}
	if ev != (purchase.PaymentEvent{ID: "evt_01", Kind: purchase.EventPaid, TransactionID: "txn_01hv8wptq8987qeep44cyrewp9"}) {
		t.Errorf("event = %+v", ev)
	}
}

func TestParseWebhook_SignatureRules(t *testing.T) {
	v := newVerifier(t)
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	good := paddletest.Sign(webhookSecret, webhookNow, body)
	ts := strconv.FormatInt(webhookNow.Unix(), 10)
	h1 := strings.TrimPrefix(good, "ts="+ts+";h1=")
	cases := map[string]struct {
		header string
		body   []byte
	}{
		"missing_header":          {"", body},
		"body_changed":            {good, append(append([]byte{}, body...), ' ')},
		"body_reserialized":       {good, []byte(strings.ReplaceAll(string(body), `":"`, `": "`))},
		"wrong_secret":            {paddletest.Sign(webhookSecret+"x", webhookNow, body), body},
		"older_than_5_minutes":    {paddletest.Sign(webhookSecret, webhookNow.Add(-5*time.Minute-time.Second), body), body},
		"more_than_5_min_ahead":   {paddletest.Sign(webhookSecret, webhookNow.Add(5*time.Minute+time.Second), body), body},
		"no_ts":                   {"h1=" + h1, body},
		"no_h1":                   {"ts=" + ts, body},
		"ts_not_number":           {"ts=abc;h1=" + h1, body},
		"ts_negative":             {"ts=-" + ts + ";h1=" + h1, body},
		"two_ts":                  {"ts=" + ts + ";ts=" + ts + ";h1=" + h1, body},
		"part_without_equals":     {"ts=" + ts + ";h1", body},
		"h1_not_hex":              {"ts=" + ts + ";h1=zz" + h1[2:], body},
		"h1_truncated":            {"ts=" + ts + ";h1=" + h1[:40], body},
		"other_scheme_only":       {"ts=" + ts + ";v1=" + h1, body},
		"signature_for_other_ts":  {"ts=" + strconv.FormatInt(webhookNow.Unix()-1, 10) + ";h1=" + h1, body},
		"garbage":                 {"not a signature", body},
		"very_long_ts":            {"ts=1234567890123456789;h1=" + h1, body},
		"signature_of_empty_body": {paddletest.Sign(webhookSecret, webhookNow, nil), body},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := v.ParseWebhook(tc.header, tc.body); !errors.Is(err, purchase.ErrInvalidSignature) {
				t.Errorf("ParseWebhook(%q) error = %v, want ErrInvalidSignature", tc.header, err)
			}
		})
	}
}

func TestParseWebhook_ToleranceEdgesAndRotation(t *testing.T) {
	v := newVerifier(t)
	body := paddletest.TransactionCompleted("evt_01", "txn_01hv8wptq8987qeep44cyrewp9")
	for _, at := range []time.Time{webhookNow.Add(-5 * time.Minute), webhookNow.Add(5 * time.Minute)} {
		if _, err := v.ParseWebhook(paddletest.Sign(webhookSecret, at, body), body); err != nil {
			t.Errorf("signature at %v error = %v, want accepted", at.Sub(webhookNow), err)
		}
	}
	good := paddletest.Sign(webhookSecret, webhookNow, body)
	ts := strconv.FormatInt(webhookNow.Unix(), 10)
	h1 := strings.TrimPrefix(good, "ts="+ts+";h1=")
	rotated := "ts=" + ts + ";h1=" + strings.Repeat("0", 64) + "; h1=" + h1
	if _, err := v.ParseWebhook(rotated, body); err != nil {
		t.Errorf("header with an old and a new h1 error = %v, want accepted", err)
	}
}

func TestParseWebhook_EventMapping(t *testing.T) {
	v := newVerifier(t)
	const txn = "txn_01hv8wptq8987qeep44cyrewp9"
	cases := []struct {
		name string
		body []byte
		want purchase.PaymentEvent
	}{
		{"completed", paddletest.TransactionCompleted("evt_1", txn), purchase.PaymentEvent{ID: "evt_1", Kind: purchase.EventPaid, TransactionID: txn}},
		{"refund_created_approved", paddletest.Adjustment("evt_2", "adjustment.created", txn, "refund", "approved"), purchase.PaymentEvent{ID: "evt_2", Kind: purchase.EventRefunded, TransactionID: txn}},
		{"refund_updated_approved", paddletest.Adjustment("evt_3", "adjustment.updated", txn, "refund", "approved"), purchase.PaymentEvent{ID: "evt_3", Kind: purchase.EventRefunded, TransactionID: txn}},
		{"refund_pending_approval", paddletest.Adjustment("evt_4", "adjustment.created", txn, "refund", "pending_approval"), purchase.PaymentEvent{ID: "evt_4", Kind: purchase.EventIgnored}},
		{"refund_rejected", paddletest.Adjustment("evt_5", "adjustment.updated", txn, "refund", "rejected"), purchase.PaymentEvent{ID: "evt_5", Kind: purchase.EventIgnored}},
		{"refund_reversed", paddletest.Adjustment("evt_6", "adjustment.updated", txn, "refund", "reversed"), purchase.PaymentEvent{ID: "evt_6", Kind: purchase.EventIgnored}},
		{"credit_approved", paddletest.Adjustment("evt_7", "adjustment.created", txn, "credit", "approved"), purchase.PaymentEvent{ID: "evt_7", Kind: purchase.EventIgnored}},
		{"transaction_paid", []byte(`{"event_id":"evt_8","event_type":"transaction.paid","data":{"id":"` + txn + `"}}`), purchase.PaymentEvent{ID: "evt_8", Kind: purchase.EventIgnored}},
		{"unknown_type", []byte(`{"event_id":"evt_9","event_type":"subscription.created","data":{"id":"sub_1"}}`), purchase.PaymentEvent{ID: "evt_9", Kind: purchase.EventIgnored}},
		{"empty_event_id", paddletest.TransactionCompleted("", txn), purchase.PaymentEvent{Kind: purchase.EventIgnored}},
		{"completed_without_id", paddletest.TransactionCompleted("evt_10", ""), purchase.PaymentEvent{ID: "evt_10", Kind: purchase.EventIgnored}},
		{"refund_without_transaction", paddletest.Adjustment("evt_11", "adjustment.created", "", "refund", "approved"), purchase.PaymentEvent{ID: "evt_11", Kind: purchase.EventIgnored}},
		{"not_json", []byte("not json"), purchase.PaymentEvent{Kind: purchase.EventIgnored}},
		{"data_not_object", []byte(`{"event_id":"evt_12","event_type":"transaction.completed","data":"x"}`), purchase.PaymentEvent{ID: "evt_12", Kind: purchase.EventIgnored}},
		{"no_data", []byte(`{"event_id":"evt_13","event_type":"transaction.completed"}`), purchase.PaymentEvent{ID: "evt_13", Kind: purchase.EventIgnored}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.ParseWebhook(paddletest.Sign(webhookSecret, webhookNow, tc.body), tc.body)
			if err != nil {
				t.Fatalf("ParseWebhook error = %v", err)
			}
			if got != tc.want {
				t.Errorf("event = %+v, want %+v", got, tc.want)
			}
		})
	}
}
