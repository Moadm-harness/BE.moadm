package purchase

import "time"

// PaymentEventKind is the meaning of a payment webhook event for a purchase.
type PaymentEventKind string

const (
	EventPaid     PaymentEventKind = "paid"
	EventRefunded PaymentEventKind = "refunded"
	EventIgnored  PaymentEventKind = "ignored"
)

// PaymentRequest is what the payment provider needs to open a transaction.
type PaymentRequest struct {
	PurchaseID string
	Title      string
	AmountKrw  int64
}

// PaymentEvent is a verified webhook event from the payment provider.
type PaymentEvent struct {
	ID            string
	Kind          PaymentEventKind
	TransactionID string
}

// Usable reports whether the event can change a purchase: it is paid or refunded and has both IDs.
func (e PaymentEvent) Usable() bool {
	return (e.Kind == EventPaid || e.Kind == EventRefunded) && e.ID != "" && e.TransactionID != ""
}

// Status is the payment state of a purchase.
type Status string

const (
	StatusPending  Status = "pending"
	StatusPaid     Status = "paid"
	StatusRefunded Status = "refunded"
)

// Next returns the state after a payment event and whether the event changes it.
// Refunded is final, so a late "paid" event after a refund changes nothing.
func (s Status) Next(kind PaymentEventKind) (Status, bool) {
	switch {
	case kind == EventPaid && s == StatusPending:
		return StatusPaid, true
	case kind == EventRefunded && (s == StatusPending || s == StatusPaid):
		return StatusRefunded, true
	}
	return s, false
}

// Purchase is one buyer's purchase of a preset at the price of that moment. An empty TransactionID means a free purchase.
type Purchase struct {
	ID            string
	PresetID      string
	BuyerID       string
	SellerID      string
	AmountKrw     int64
	Status        Status
	TransactionID string
	CreatedAt     time.Time
	PaidAt        time.Time
	RefundedAt    time.Time
}

// EventOutcome tells what a verified webhook event did.
type EventOutcome string

const (
	OutcomeApplied            EventOutcome = "applied"
	OutcomeUnchanged          EventOutcome = "unchanged"
	OutcomeDuplicate          EventOutcome = "duplicate"
	OutcomeUnknownTransaction EventOutcome = "unknown_transaction"
	OutcomeIgnored            EventOutcome = "ignored"
)
