package paddletest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// Sign returns a Paddle-Signature header value for body, made with secret at ts.
func Sign(secret string, ts time.Time, body []byte) string {
	stamp := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + ":"))
	mac.Write(body)
	return "ts=" + stamp + ";h1=" + hex.EncodeToString(mac.Sum(nil))
}

// TransactionCompleted returns a transaction.completed event body.
func TransactionCompleted(eventID, transactionID string) []byte {
	return event(eventID, "transaction.completed", map[string]string{"id": transactionID, "status": "completed"})
}

// Adjustment returns an adjustment event body (eventType adjustment.created or adjustment.updated) for transactionID.
func Adjustment(eventID, eventType, transactionID, action, status string) []byte {
	return event(eventID, eventType, map[string]string{"id": "adj_fake", "transaction_id": transactionID, "action": action, "status": status, "type": "full"})
}

func event(eventID, eventType string, data map[string]string) []byte {
	body, err := json.Marshal(map[string]any{
		"event_id":        eventID,
		"event_type":      eventType,
		"occurred_at":     "2026-01-01T00:00:00.000000Z",
		"notification_id": "ntf_fake",
		"data":            data,
	})
	if err != nil {
		panic(fmt.Sprintf("paddletest: marshal event: %v", err))
	}
	return body
}
