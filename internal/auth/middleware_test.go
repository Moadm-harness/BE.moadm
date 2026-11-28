package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

func testKey(c string) string {
	return auth.KeyPrefix + strings.Repeat(c, 43)
}

var (
	keyActive     = testKey("A")
	keyTrial      = testKey("B")
	keyRevoked    = testKey("C")
	keyPastDue    = testKey("D")
	keyPaused     = testKey("E")
	keyCanceled   = testKey("F")
	keyOtherPrice = testKey("G")
	keyMissing    = testKey("H")
	keyOutage     = testKey("I")
	keyUnknown    = testKey("Z")
)

type mwEnv struct {
	*verifierEnv
	handler http.Handler
	hits    *int
}

func newMiddlewareEnv(t *testing.T) *mwEnv {
	t.Helper()
	ctx := context.Background()
	venv := newVerifierEnv(t, paddleKey)

	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil || db == nil {
		t.Fatalf("sqlitedb.Open = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlitedb.Migrate(ctx, db, auth.Migrations); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	store := auth.NewSQLiteKeyStore(db)

	keys := []struct {
		key, sub, status, price string
	}{
		{keyActive, "sub_active", "active", allowedPrice},
		{keyTrial, "sub_trial", "trialing", allowedPrice},
		{keyRevoked, "sub_revoked", "active", allowedPrice},
		{keyPastDue, "sub_pastdue", "past_due", allowedPrice},
		{keyPaused, "sub_paused", "paused", allowedPrice},
		{keyCanceled, "sub_canceled", "canceled", allowedPrice},
		{keyOtherPrice, "sub_otherprice", "active", otherPrice},
		{keyMissing, "sub_missing", "", ""},
		{keyOutage, "sub_outage", "", ""},
	}
	for _, k := range keys {
		id, err := store.Create(ctx, auth.NewKey{Hash: auth.Hash(k.key), Prefix: auth.Prefix(k.key), SubscriptionID: k.sub, Label: k.sub}, t0)
		if err != nil {
			t.Fatalf("Create(%s): %v", k.sub, err)
		}
		if k.status != "" {
			venv.fake.SetSubscription(k.sub, k.status, k.price)
		}
		if k.key == keyRevoked {
			if err := store.Revoke(ctx, id, t0); err != nil {
				t.Fatalf("Revoke: %v", err)
			}
		}
	}
	venv.fake.SetResponseCode("sub_outage", http.StatusInternalServerError)

	mw := auth.Middleware(store, venv.verifier, slog.New(slog.NewTextHandler(venv.logs, nil)))
	if mw == nil {
		t.Fatal("Middleware returned nil")
	}
	hits := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	})
	return &mwEnv{verifierEnv: venv, handler: mw(next), hits: &hits}
}

func (e *mwEnv) do(headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	for _, h := range headers {
		req.Header.Add("Authorization", h)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func bearer(key string) string { return "Bearer " + key }

func requireStatusBody(t *testing.T, rec *httptest.ResponseRecorder, status int, wantError string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d", rec.Code, status)
	}
	body, _ := io.ReadAll(rec.Body)
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("body %q is not JSON: %v", body, err)
	}
	if want := map[string]any{"error": wantError}; !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}

func TestMiddleware_AC10_TrialingAllowed(t *testing.T) {
	env := newMiddlewareEnv(t)
	rec := env.do(bearer(keyTrial))
	if rec.Code != http.StatusOK || *env.hits != 1 {
		t.Fatalf("status = %d hits = %d, want 200 and next called", rec.Code, *env.hits)
	}
}

func TestMiddleware_AC11_PaddleCalledOnceWithin5Minutes(t *testing.T) {
	env := newMiddlewareEnv(t)
	if rec := env.do(bearer(keyActive)); rec.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rec.Code)
	}
	env.clock.Advance(4 * time.Minute)
	if rec := env.do(bearer(keyActive)); rec.Code != http.StatusOK {
		t.Fatalf("second status = %d, want 200", rec.Code)
	}
	if got := env.fake.Calls("sub_active"); got != 1 {
		t.Errorf("paddle calls = %d, want 1", got)
	}
}

func TestMiddleware_EC17_Unauthorized(t *testing.T) {
	cases := map[string][]string{
		"no header":        nil,
		"malformed key":    {"Bearer xyz"},
		"unregistered key": {bearer(keyUnknown)},
		"revoked key":      {bearer(keyRevoked)},
	}
	for name, headers := range cases {
		t.Run(name, func(t *testing.T) {
			env := newMiddlewareEnv(t)
			rec := env.do(headers...)
			requireStatusBody(t, rec, http.StatusUnauthorized, "unauthorized")
			if got := rec.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, "Bearer") {
				t.Errorf("WWW-Authenticate = %q, want Bearer", got)
			}
			if *env.hits != 0 {
				t.Errorf("next handler called %d times, want 0", *env.hits)
			}
		})
	}
}

func TestMiddleware_EC18_DisallowedStatus(t *testing.T) {
	cases := map[string]string{"past_due": keyPastDue, "paused": keyPaused, "canceled": keyCanceled}
	for name, key := range cases {
		t.Run(name, func(t *testing.T) {
			env := newMiddlewareEnv(t)
			requireStatusBody(t, env.do(bearer(key)), http.StatusForbidden, "subscription required")
		})
	}
}

func TestMiddleware_EC19_PriceNotAllowed(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusBody(t, env.do(bearer(keyOtherPrice)), http.StatusForbidden, "subscription required")
}

func TestMiddleware_EC20_PaddleNotFoundDeniedAndCached(t *testing.T) {
	env := newMiddlewareEnv(t)
	requireStatusBody(t, env.do(bearer(keyMissing)), http.StatusForbidden, "subscription required")
	env.clock.Advance(time.Minute)
	requireStatusBody(t, env.do(bearer(keyMissing)), http.StatusForbidden, "subscription required")
	if got := env.fake.Calls("sub_missing"); got != 1 {
		t.Errorf("paddle calls = %d, want 1 (deny cached)", got)
	}
}

func TestMiddleware_EC22_Unavailable(t *testing.T) {
	env := newMiddlewareEnv(t)
	rec := env.do(bearer(keyOutage))
	requireStatusBody(t, rec, http.StatusServiceUnavailable, "subscription check unavailable")
	if got := rec.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
}

func TestMiddleware_EC31_BearerParsing(t *testing.T) {
	t.Run("lowercase scheme allowed", func(t *testing.T) {
		env := newMiddlewareEnv(t)
		if rec := env.do("bearer " + keyActive); rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
	t.Run("two authorization headers rejected", func(t *testing.T) {
		env := newMiddlewareEnv(t)
		requireStatusBody(t, env.do(bearer(keyActive), bearer(keyActive)), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("unregistered key body equals other 401", func(t *testing.T) {
		env := newMiddlewareEnv(t)
		unknown := env.do(bearer(keyUnknown))
		missing := env.do()
		if unknown.Code != http.StatusUnauthorized || missing.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d / %d, want 401 / 401", unknown.Code, missing.Code)
		}
		if unknown.Body.String() != missing.Body.String() {
			t.Errorf("bodies differ: %q vs %q", unknown.Body.String(), missing.Body.String())
		}
	})
}
