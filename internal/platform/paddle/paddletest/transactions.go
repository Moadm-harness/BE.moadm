package paddletest

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

const (
	transactionsPath = "/transactions"
	idAlphabet       = "abcdefghijklmnopqrstuvwxyz0123456789"
	idLength         = 26
	maxRequestBytes  = 1 << 20
)

// TransactionBody is the part of a create-transaction request the fake checks and keeps.
type TransactionBody struct {
	Items []struct {
		Quantity int `json:"quantity"`
		Price    struct {
			Description string `json:"description"`
			Name        string `json:"name"`
			UnitPrice   struct {
				Amount       string `json:"amount"`
				CurrencyCode string `json:"currency_code"`
			} `json:"unit_price"`
			Product struct {
				Name        string `json:"name"`
				TaxCategory string `json:"tax_category"`
			} `json:"product"`
		} `json:"price"`
	} `json:"items"`
	CurrencyCode string            `json:"currency_code"`
	CustomData   map[string]string `json:"custom_data"`
}

// Transaction is one create-transaction call the fake accepted. Authorization holds the raw header.
type Transaction struct {
	Authorization string
	PaddleVersion string
	Body          TransactionBody
	ID            string
}

// SetTransactionResponseCode makes later create-transaction calls get code with a Paddle-style error body. Zero turns it off.
func (f *Fake) SetTransactionResponseCode(code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.txnCode = code
}

// Transactions returns the accepted create-transaction calls in order.
func (f *Fake) Transactions() []Transaction {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Transaction{}, f.txns...)
}

// Why: like Paddle Billing, every accepted call gets 201 and a new random txn_ ID, so two purchases never share one.
func (f *Fake) createTransaction(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if auth != "Bearer "+f.apiKey {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": "authentication_malformed"}})
		return
	}
	var body TransactionBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes)).Decode(&body); err != nil || !validTransaction(body) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "bad_request"}})
		return
	}
	f.mu.Lock()
	code := f.txnCode
	f.mu.Unlock()
	if code != 0 {
		writeJSON(w, code, map[string]any{"error": map[string]any{"code": "forced"}})
		return
	}
	id, err := NewTransactionID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]any{"code": "internal_error"}})
		return
	}
	f.mu.Lock()
	f.txns = append(f.txns, Transaction{Authorization: auth, PaddleVersion: r.Header.Get("Paddle-Version"), Body: body, ID: id})
	f.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{"id": id, "status": "draft"},
		"meta": map[string]any{"request_id": "fake-" + id},
	})
}

func validTransaction(b TransactionBody) bool {
	if len(b.Items) != 1 || b.Items[0].Quantity != 1 || b.CurrencyCode == "" || b.Items[0].Price.UnitPrice.CurrencyCode != b.CurrencyCode {
		return false
	}
	p := b.Items[0].Price
	amount, err := strconv.ParseInt(p.UnitPrice.Amount, 10, 64)
	return err == nil && amount > 0 && len(p.Description) >= 2 && p.Name != "" && p.Product.Name != "" && p.Product.TaxCategory != ""
}

// NewTransactionID returns a random ID in Paddle's txn_ format.
func NewTransactionID() (string, error) {
	var b [idLength]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("random transaction id: %w", err)
	}
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return "txn_" + string(b[:]), nil
}
