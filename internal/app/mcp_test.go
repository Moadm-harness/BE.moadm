package app_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
)

type stubMCP struct {
	calls     atomic.Int32
	accountID atomic.Value
}

func (s *stubMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.calls.Add(1)
	s.accountID.Store(httpx.AccountID(r.Context()))
	w.WriteHeader(http.StatusOK)
}

func withMCP(e *testEnv, h http.Handler) *testEnv {
	e.t.Helper()
	v := *e
	v.opts.MCP = h
	v.h = app.NewHandler(v.cfg, v.db, v.opts)
	return &v
}

func TestEC23_MCP_DisabledWithoutPaddle(t *testing.T) {
	e := newEnv(t)
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		r := e.do(method, "/mcp", "", "{}")
		expectError(t, r, http.StatusServiceUnavailable, "SAASINFO_DISABLED")
	}
	expectStatus(t, e.do(http.MethodGet, "/healthz", "", nil), http.StatusOK)
}

// Why: /mcp is a paid feature, so a mounted handler stays closed unless the subscription settings are complete.
func TestMCP_ClosedWithoutSubscriptionSettings(t *testing.T) {
	stub := &stubMCP{}
	e := withMCP(newEnv(t), stub)
	key := e.rotateKey(e.newAccount())

	expectError(t, e.do(http.MethodPost, "/mcp", bearer(key), "{}"), http.StatusServiceUnavailable, "SAASINFO_DISABLED")
	if n := stub.calls.Load(); n != 0 {
		t.Errorf("MCP handler called %d times, want 0", n)
	}
}

func TestMCP_RequiresSubscription(t *testing.T) {
	stub := &stubMCP{}
	e := withMCP(newEnv(t, withSubscription()), stub)

	none := e.rotateKey(e.newAccountWithoutSubscription())
	expectError(t, e.do(http.MethodPost, "/mcp", bearer(none), "{}"), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	canceled, _ := e.subscribedAccount(storedSub{status: "canceled"})
	expectError(t, e.do(http.MethodPost, "/mcp", bearer(e.rotateKey(canceled)), "{}"), http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	if n := stub.calls.Load(); n != 0 {
		t.Fatalf("MCP handler called %d times without a valid subscription, want 0", n)
	}

	for _, status := range []string{"active", "trialing", "past_due"} {
		acc, _ := e.subscribedAccount(storedSub{status: status})
		expectStatus(t, e.do(http.MethodPost, "/mcp", bearer(e.rotateKey(acc)), "{}"), http.StatusOK)
	}
}

func TestMCP_RequiresAccountKey(t *testing.T) {
	stub := &stubMCP{}
	e := withMCP(newEnv(t, withSubscription()), stub)
	acc, _ := e.subscribedAccount(storedSub{status: "active"})

	expectError(t, e.do(http.MethodPost, "/mcp", "", "{}"), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
	expectError(t, e.do(http.MethodPost, "/mcp", bearer("mk_unknown"), "{}"), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
	if n := stub.calls.Load(); n != 0 {
		t.Fatalf("MCP handler called %d times without a valid key, want 0", n)
	}

	key := e.rotateKey(acc)
	r := e.do(http.MethodPost, "/mcp", bearer(key), "{}")
	expectStatus(t, r, http.StatusOK)
	if got, _ := stub.accountID.Load().(string); got != acc.ID {
		t.Errorf("account in MCP context = %q, want %q", got, acc.ID)
	}
	if got := r.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestEC27_MCP_DeclaredOversizedBodyRejectedBeforeAuth(t *testing.T) {
	stub := &stubMCP{}
	e := withMCP(newEnv(t), stub)

	r := e.do(http.MethodPost, "/mcp", "", strings.Repeat(" ", 64<<10+1))
	expectError(t, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
	if n := stub.calls.Load(); n != 0 {
		t.Errorf("MCP handler called %d times, want 0", n)
	}
}
