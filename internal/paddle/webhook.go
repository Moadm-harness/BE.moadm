package paddle

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdk "github.com/PaddleHQ/paddle-go-sdk/v6"
)

// WebhookVerifier checks the Paddle-Signature header of webhook requests.
type WebhookVerifier struct {
	verifier *sdk.WebhookVerifier
}

// NewWebhookVerifier returns a WebhookVerifier for the webhook secret.
func NewWebhookVerifier(secret string) *WebhookVerifier {
	return &WebhookVerifier{verifier: sdk.NewWebhookVerifier(secret)}
}

// Verify returns ErrInvalidSignature when the signature is missing or wrong. It refills r.Body.
func (v *WebhookVerifier) Verify(r *http.Request) error {
	ok, err := v.verifier.Verify(r)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSignature, err)
	}
	// Why: the SDK reports an HMAC mismatch as (false, nil), not as an error.
	if !ok {
		return ErrInvalidSignature
	}
	return nil
}

type envelopeJSON struct {
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	OccurredAt string          `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

type subscriptionJSON struct {
	ID                   string          `json:"id"`
	Status               string          `json:"status"`
	CustomerID           string          `json:"customer_id"`
	CreatedAt            string          `json:"created_at"`
	UpdatedAt            string          `json:"updated_at"`
	CurrentBillingPeriod *periodJSON     `json:"current_billing_period"`
	ScheduledChange      *changeJSON     `json:"scheduled_change"`
	Items                []itemJSON      `json:"items"`
	CustomData           json.RawMessage `json:"custom_data"`
}

type periodJSON struct {
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

type changeJSON struct {
	Action      string `json:"action"`
	EffectiveAt string `json:"effective_at"`
}

type itemJSON struct {
	Price struct {
		ID string `json:"id"`
	} `json:"price"`
}

// DecodeEvent decodes a webhook body. It returns ErrInvalidPayload for a malformed body.
func DecodeEvent(body []byte) (Event, error) {
	var env envelopeJSON
	if err := json.Unmarshal(body, &env); err != nil {
		return Event{}, fmt.Errorf("%w: %w", ErrInvalidPayload, err)
	}
	if env.EventID == "" || env.EventType == "" || env.OccurredAt == "" {
		return Event{}, fmt.Errorf("%w: event_id, event_type, and occurred_at are required", ErrInvalidPayload)
	}
	occurredAt, err := parseTime("occurred_at", env.OccurredAt)
	if err != nil {
		return Event{}, err
	}

	ev := Event{ID: env.EventID, Type: env.EventType, OccurredAt: occurredAt}
	if !strings.HasPrefix(env.EventType, "subscription.") {
		return ev, nil
	}
	var data subscriptionJSON
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return Event{}, fmt.Errorf("%w: data: %w", ErrInvalidPayload, err)
	}
	sub, err := data.toSubscription(customUserID(data.CustomData))
	if err != nil {
		return Event{}, err
	}
	ev.Subscription = &sub
	return ev, nil
}

func (s subscriptionJSON) toSubscription(customUserID string) (Subscription, error) {
	if s.ID == "" {
		return Subscription{}, fmt.Errorf("%w: data.id is empty", ErrInvalidPayload)
	}
	sub := Subscription{ID: s.ID, CustomerID: s.CustomerID, Status: s.Status, CustomUserID: customUserID}
	var err error
	if sub.CreatedAt, err = parseOptionalTime("created_at", s.CreatedAt); err != nil {
		return Subscription{}, err
	}
	if sub.UpdatedAt, err = parseOptionalTime("updated_at", s.UpdatedAt); err != nil {
		return Subscription{}, err
	}
	if p := s.CurrentBillingPeriod; p != nil {
		if sub.CurrentPeriodStart, err = parseTimePtr("current_billing_period.starts_at", p.StartsAt); err != nil {
			return Subscription{}, err
		}
		if sub.CurrentPeriodEnd, err = parseTimePtr("current_billing_period.ends_at", p.EndsAt); err != nil {
			return Subscription{}, err
		}
	}
	if c := s.ScheduledChange; c != nil {
		effectiveAt, err := parseTime("scheduled_change.effective_at", c.EffectiveAt)
		if err != nil {
			return Subscription{}, err
		}
		sub.ScheduledChange = &ScheduledChange{Action: c.Action, EffectiveAt: effectiveAt}
	}
	for _, item := range s.Items {
		if item.Price.ID != "" {
			sub.PriceIDs = append(sub.PriceIDs, item.Price.ID)
		}
	}
	return sub, nil
}

func customUserID(raw json.RawMessage) string {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return ""
	}
	userID, _ := data["user_id"].(string)
	return userID
}

func parseTime(field, value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %s is not an RFC 3339 time", ErrInvalidPayload, field)
	}
	return t.UTC(), nil
}

func parseOptionalTime(field, value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return parseTime(field, value)
}

func parseTimePtr(field, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := parseTime(field, value)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
