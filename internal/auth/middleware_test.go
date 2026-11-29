package auth_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
)

const (
	accActive     = "active"
	accTrial      = "trial"
	accUnlinked   = "unlinked"
	accPastDue    = "pastdue"
	accPaused     = "paused"
	accCanceled   = "canceled"
	accOtherPrice = "otherprice"
	accMissing    = "missing"
	accOutage     = "outage"
)

type mwEnv struct {
	*verifierEnv
	handler http.Handler
	hits    *int
}

func openAppDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := app.OpenDatabase(context.Background(), filepath.Join(t.TempDir(), "auth.db"), app.EmbeddedMigrations())
	if err != nil || db == nil {
		t.Fatalf("app.OpenDatabase = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertAccount(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, 'hash', '2026-01-01T00:00:00.000Z')`,
		id, id+"@example.com"); err != nil {
		t.Fatalf("insert account %s: %v", id, err)
	}
}

func newMiddlewareEnv(t *testing.T) *mwEnv {
	t.Helper()
	ctx := context.Background()
	venv := newVerifierEnv(t, paddleKey)
	db := openAppDB(t)
	store := auth.NewSQLiteSubscriptionStore(db)

	accounts := []struct {
		id, sub, status, price string
	}{
		{accActive, "sub_active", "active", allowedPrice},
		{accTrial, "sub_trial", "trialing", allowedPrice},
		{accUnlinked, "", "", ""},
		{accPastDue, "sub_pastdue", "past_due", allowedPrice},
		{accPaused, "sub_paused", "paused", allowedPrice},
		{accCanceled, "sub_canceled", "canceled", allowedPrice},
		{accOtherPrice, "sub_otherprice", "active", otherPrice},
		{accMissing, "sub_missing", "", ""},
		{accOutage, "sub_outage", "", ""},
	}
	for _, a := range accounts {
		insertAccount(t, db, a.id)
		if a.sub != "" {
			if err := store.Link(ctx, a.id, a.sub, t0); err != nil {
				t.Fatalf("Link(%s): %v", a.id, err)
			}
		}
		if a.status != "" {
			venv.fake.SetSubscription(a.sub, a.status, a.price)
		}
	}
	venv.fake.SetResponseCode("sub_outage", http.StatusInternalServerError)

	mw := auth.RequireSubscription(store, venv.verifier, slog.New(slog.NewTextHandler(venv.logs, nil)))
	if mw == nil {
		t.Fatal("RequireSubscription returned nil")
	}
	hits := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	})
	return &mwEnv{verifierEnv: venv, handler: mw(next), hits: &hits}
}

func serveAs(h http.Handler, accountID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	if accountID != "" {
		req = req.WithContext(httpx.WithAccountID(req.Context(), accountID))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (e *mwEnv) do(accountID string) *httptest.ResponseRecorder {
	return serveAs(e.handler, accountID)
}

func requireStatusCode(t *testing.T, rec *httptest.ResponseRecorder, status int, wantCode string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d body %q, want %d", rec.Code, rec.Body.String(), status)
	}
	var got struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if got.Code != wantCode || got.Message == "" {
		t.Errorf("body = %+v, want code %s with a message", got, wantCode)
	}
}

func TestMiddleware_AC10_TrialingAllowed(t *testing.T) {
	env := newMiddlewareEnv(t)
	rec := env.do(accTrial)
	if rec.Code != http.StatusOK || *env.hits != 1 {
		t.Fatalf("status = %d hits = %d, want 200 and next called", rec.Code, *env.hits)
	}
}

func TestMiddleware_AC11_PaddleCalledOnceWithin5Minutes(t *testing.T) {
	env := newMiddlewareEnv(t)
	if rec := env.do(accActive); rec.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rec.Code)
	}
	env.clock.Advance(4 * time.Minute)
	if rec := env.do(accActive); rec.Code != http.StatusOK {
		t.Fatalf("second status = %d, want 200", rec.Code)
	}
	if got := env.fake.Calls("sub_active"); got != 1 {
		t.Errorf("paddle calls = %d, want 1", got)
	}
}

func TestMiddleware_EC17_NoAuthenticatedAccount(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusCode(t, env.do(""), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
	if *env.hits != 0 {
		t.Errorf("next handler called %d times, want 0", *env.hits)
	}
}

func TestMiddleware_UnlinkedAccountForbiddenWithoutPaddle(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusCode(t, env.do(accUnlinked), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	if *env.hits != 0 {
		t.Errorf("next handler called %d times, want 0", *env.hits)
	}
	if got := env.fake.TotalCalls(); got != 0 {
		t.Errorf("paddle calls = %d, want 0", got)
	}
}

func TestMiddleware_EC18_DisallowedStatus(t *testing.T) {
	for _, acc := range []string{accPastDue, accPaused, accCanceled} {
		t.Run(acc, func(t *testing.T) {
			env := newMiddlewareEnv(t)
			requireStatusCode(t, env.do(acc), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
		})
	}
}

func TestMiddleware_EC19_PriceNotAllowed(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusCode(t, env.do(accOtherPrice), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
}

func TestMiddleware_EC20_PaddleNotFoundDeniedAndCached(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusCode(t, env.do(accMissing), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	env.clock.Advance(time.Minute)
	requireStatusCode(t, env.do(accMissing), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	if got := env.fake.Calls("sub_missing"); got != 1 {
		t.Errorf("paddle calls = %d, want 1 (deny cached)", got)
	}
}

func TestMiddleware_EC22_Unavailable(t *testing.T) {
	env := newMiddlewareEnv(t)
	rec := env.do(accOutage)
	requireStatusCode(t, rec, http.StatusServiceUnavailable, "SUBSCRIPTION_CHECK_UNAVAILABLE")
	if got := rec.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
}

type failingStore struct{}

func (failingStore) SubscriptionForAccount(context.Context, string) (string, error) {
	return "", fmt.Errorf("구독 연결 조회 실패: %w", sql.ErrConnDone)
}

func TestMiddleware_StoreErrorIsInternalError(t *testing.T) {
	venv := newVerifierEnv(t, paddleKey)
	h := auth.RequireSubscription(failingStore{}, venv.verifier, slog.New(slog.NewTextHandler(venv.logs, nil)))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	requireStatusCode(t, serveAs(h, accActive), http.StatusInternalServerError, "INTERNAL_ERROR")
	if !strings.Contains(venv.logs.String(), "request failed") {
		t.Errorf("log missing the store error:\n%s", venv.logs.String())
	}
}
