package paddle

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// SignatureHeader is the request header that carries the webhook signature.
const SignatureHeader = "Paddle-Signature"

const (
	// Why: Paddle's own default is 5 seconds; 5 minutes leaves room for clock skew between Paddle and this server.
	signatureTolerance = 5 * time.Minute
	maxTimestampDigits = 12

	eventTransactionCompleted = "transaction.completed"
	eventAdjustmentCreated    = "adjustment.created"
	eventAdjustmentUpdated    = "adjustment.updated"
	adjustmentRefund          = "refund"
	adjustmentApproved        = "approved"
)

// WebhookVerifier checks Paddle webhook signatures with the notification destination's secret key.
type WebhookVerifier struct {
	secret []byte
	clock  clock.Clock
}

// NewWebhookVerifier returns a WebhookVerifier. The clock decides whether a signature timestamp is too old.
func NewWebhookVerifier(secret string, c clock.Clock) (*WebhookVerifier, error) {
	if secret == "" {
		return nil, errors.New("paddle webhook secret is empty")
	}
	return &WebhookVerifier{secret: []byte(secret), clock: c}, nil
}

// ParseWebhook verifies the Paddle-Signature value against the raw body and maps the event.
// A bad signature gives purchase.ErrInvalidSignature. A valid signature on a body it cannot use gives an EventIgnored event.
func (v *WebhookVerifier) ParseWebhook(signature string, rawBody []byte) (purchase.PaymentEvent, error) {
	if !v.validSignature(signature, rawBody) {
		return purchase.PaymentEvent{}, purchase.ErrInvalidSignature
	}
	return parseEvent(rawBody), nil
}

func (v *WebhookVerifier) validSignature(header string, body []byte) bool {
	ts, sigs, ok := parseSignatureHeader(header)
	if !ok {
		return false
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	age := v.clock.Now().Sub(time.Unix(sec, 0))
	if age > signatureTolerance || age < -signatureTolerance {
		return false
	}
	mac := hmac.New(sha256.New, v.secret)
	mac.Write([]byte(ts + ":"))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, s := range sigs {
		got, err := hex.DecodeString(s)
		if err == nil && hmac.Equal(got, want) {
			return true
		}
	}
	return false
}

// Why: during a secret rotation Paddle may send more than one h1 value; any one that matches is enough.
func parseSignatureHeader(header string) (string, []string, bool) {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ";") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			return "", nil, false
		}
		switch key {
		case "ts":
			if ts != "" {
				return "", nil, false
			}
			ts = value
		case "h1":
			sigs = append(sigs, value)
		}
	}
	if ts == "" || len(ts) > maxTimestampDigits || strings.Trim(ts, "0123456789") != "" || len(sigs) == 0 {
		return "", nil, false
	}
	return ts, sigs, true
}

type envelope struct {
	EventID   string          `json:"event_id"`
	EventType string          `json:"event_type"`
	Data      json.RawMessage `json:"data"`
}

type eventData struct {
	ID            string `json:"id"`
	TransactionID string `json:"transaction_id"`
	Action        string `json:"action"`
	Status        string `json:"status"`
}

// Why: transaction.paid means Paddle has not finished processing yet, so only transaction.completed counts as paid.
func parseEvent(body []byte) purchase.PaymentEvent {
	ignored := purchase.PaymentEvent{Kind: purchase.EventIgnored}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return ignored
	}
	ignored.ID = env.EventID
	var data eventData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return ignored
	}
	ev := ignored
	switch env.EventType {
	case eventTransactionCompleted:
		ev.Kind, ev.TransactionID = purchase.EventPaid, data.ID
	case eventAdjustmentCreated, eventAdjustmentUpdated:
		if data.Action == adjustmentRefund && data.Status == adjustmentApproved {
			ev.Kind, ev.TransactionID = purchase.EventRefunded, data.TransactionID
		}
	}
	if ev.Kind != purchase.EventIgnored && !ev.Usable() {
		return ignored
	}
	return ev
}
