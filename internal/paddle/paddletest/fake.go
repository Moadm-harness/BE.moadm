package paddletest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const subscriptionsPrefix = "/subscriptions/"

type Fake struct {
	apiKey string

	mu    sync.Mutex
	subs  map[string]subscription
	codes map[string]int
	raws  map[string]string
	gate  chan struct{}
	calls map[string]int
	total int

	txns    []Transaction
	txnCode int
}

type subscription struct {
	status   string
	priceIDs []string
}

func New(apiKey string) *Fake {
	return &Fake{
		apiKey: apiKey,
		subs:   map[string]subscription{},
		codes:  map[string]int{},
		raws:   map[string]string{},
		calls:  map[string]int{},
	}
}

func NewServer(apiKey string) (*Fake, *httptest.Server) {
	f := New(apiKey)
	return f, httptest.NewServer(f)
}

func (f *Fake) SetSubscription(id, status string, priceIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[id] = subscription{status: status, priceIDs: append([]string(nil), priceIDs...)}
}

func (f *Fake) RemoveSubscription(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.subs, id)
}

func (f *Fake) SetResponseCode(id string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == 0 {
		delete(f.codes, id)
		return
	}
	f.codes[id] = code
}

func (f *Fake) SetRawBody(id, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if body == "" {
		delete(f.raws, id)
		return
	}
	f.raws[id] = body
}

func (f *Fake) SetGate(gate chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gate = gate
}

func (f *Fake) Calls(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[id]
}

func (f *Fake) TotalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.total
}

func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == transactionsPath {
		f.createTransaction(w, r)
		return
	}
	if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, subscriptionsPrefix) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found"}})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, subscriptionsPrefix)

	f.mu.Lock()
	f.calls[id]++
	f.total++
	gate := f.gate
	f.mu.Unlock()

	if gate != nil {
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
	}

	if r.Header.Get("Authorization") != "Bearer "+f.apiKey {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": "authentication_malformed"}})
		return
	}

	f.mu.Lock()
	code, hasCode := f.codes[id]
	raw, hasRaw := f.raws[id]
	sub, hasSub := f.subs[id]
	f.mu.Unlock()

	switch {
	case hasCode:
		writeJSON(w, code, map[string]any{"error": map[string]any{"code": "forced"}})
	case hasRaw:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(raw))
	case !hasSub:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "entity_not_found"}})
	default:
		items := make([]any, 0, len(sub.priceIDs))
		for _, p := range sub.priceIDs {
			items = append(items, map[string]any{"price": map[string]any{"id": p}})
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
			"id":     id,
			"status": sub.status,
			"items":  items,
		}})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
