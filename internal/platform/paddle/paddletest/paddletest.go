package paddletest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	idAlphabet      = "abcdefghijklmnopqrstuvwxyz0123456789"
	idLength        = 26
	maxRequestBytes = 1 << 20
)

// TransactionBody is the part of a create-transaction request the stub checks and keeps.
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

// Request is one create-transaction call the stub received. Authorization holds the raw header.
type Request struct {
	Authorization string
	PaddleVersion string
	Body          TransactionBody
	TransactionID string
}

// Handler answers POST .../transactions with 201 and a new random txn_ ID, like Paddle Billing.
type Handler struct {
	mu       sync.Mutex
	requests []Request
	status   int
}

// NewHandler returns a Handler that accepts every well-formed request.
func NewHandler() *Handler {
	return &Handler{}
}

// FailWith makes the next requests get status with a Paddle-style error body. Zero turns it off.
func (h *Handler) FailWith(status int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status = status
}

// Requests returns the accepted requests in order.
func (h *Handler) Requests() []Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Request{}, h.requests...)
}

// ServeHTTP implements the create-transaction endpoint.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/transactions") {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) == "" {
		writeError(w, http.StatusUnauthorized, "authentication_missing")
		return
	}
	var body TransactionBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes)).Decode(&body); err != nil || !valid(body) {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	h.mu.Lock()
	status := h.status
	h.mu.Unlock()
	if status != 0 {
		writeError(w, status, "internal_error")
		return
	}
	id, err := NewTransactionID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	h.mu.Lock()
	h.requests = append(h.requests, Request{Authorization: auth, PaddleVersion: r.Header.Get("Paddle-Version"), Body: body, TransactionID: id})
	h.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]string{"id": id, "status": "draft"},
		"meta": map[string]string{"request_id": "stub-" + id},
	})
}

func valid(b TransactionBody) bool {
	if len(b.Items) != 1 || b.Items[0].Quantity != 1 || b.CurrencyCode == "" || b.Items[0].Price.UnitPrice.CurrencyCode != b.CurrencyCode {
		return false
	}
	p := b.Items[0].Price
	amount, err := strconv.ParseInt(p.UnitPrice.Amount, 10, 64)
	return err == nil && amount > 0 && len(p.Description) >= 2 && p.Name != "" && p.Product.Name != "" && p.Product.TaxCategory != ""
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"type": "request_error", "code": code, "detail": "paddletest stub"}})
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
	return event(eventID, eventType, map[string]string{"id": "adj_stub", "transaction_id": transactionID, "action": action, "status": status, "type": "full"})
}

func event(eventID, eventType string, data map[string]string) []byte {
	body, err := json.Marshal(map[string]any{
		"event_id":        eventID,
		"event_type":      eventType,
		"occurred_at":     "2026-01-01T00:00:00.000000Z",
		"notification_id": "ntf_stub",
		"data":            data,
	})
	if err != nil {
		panic(fmt.Sprintf("paddletest: marshal event: %v", err))
	}
	return body
}
