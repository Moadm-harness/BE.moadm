package purchase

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
