package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
)

const entitledAccount = "8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b"

type fakeChecker struct {
	products []string
	err      error
	asked    []string
}

func (c *fakeChecker) EntitledProducts(_ context.Context, accountID string) ([]string, error) {
	c.asked = append(c.asked, accountID)
	return c.products, c.err
}

// serveEntitlement runs RequireEntitlement in front of a handler that answers 418, and reports whether that handler ran.
func serveEntitlement(c middleware.EntitlementChecker, product, accountID string) (*httptest.ResponseRecorder, bool) {
	ran := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ran = true
		w.WriteHeader(http.StatusTeapot)
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/kits", nil)
	if accountID != "" {
		req = req.WithContext(httpx.WithAccountID(req.Context(), accountID))
	}
	rec := httptest.NewRecorder()
	middleware.RequireEntitlement(c, product, slog.New(slog.NewTextHandler(io.Discard, nil)))(next).ServeHTTP(rec, req)
	return rec, ran
}

func expectBlocked(t *testing.T, rec *httptest.ResponseRecorder, ran bool, status int, code string) {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != status || body.Code != code {
		t.Errorf("response = %d %s, want %d %s", rec.Code, rec.Body.String(), status, code)
	}
	if ran {
		t.Error("the next handler ran, want it blocked")
	}
}

func TestSubAC13_RequireEntitlement_RunsNextWhenEntitled(t *testing.T) {
	c := &fakeChecker{products: []string{"ai-kit"}}
	rec, ran := serveEntitlement(c, "ai-kit", entitledAccount)
	if !ran || rec.Code != http.StatusTeapot {
		t.Errorf("next ran = %v, status = %d, want the next handler to answer 418", ran, rec.Code)
	}
	if !slices.Equal(c.asked, []string{entitledAccount}) {
		t.Errorf("checked accounts = %v, want [%s]", c.asked, entitledAccount)
	}
}

func TestSubEC04_RequireEntitlement_NoAccountIDIs401(t *testing.T) {
	c := &fakeChecker{products: []string{"ai-kit"}}
	rec, ran := serveEntitlement(c, "ai-kit", "")
	expectBlocked(t, rec, ran, http.StatusUnauthorized, "UNAUTHORIZED")
	if len(c.asked) != 0 {
		t.Errorf("checked accounts = %v, want none", c.asked)
	}
}

func TestSubEC17_RequireEntitlement_NoProductsIs403(t *testing.T) {
	rec, ran := serveEntitlement(&fakeChecker{products: []string{}}, "ai-kit", entitledAccount)
	expectBlocked(t, rec, ran, http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
}

func TestSubEC18_RequireEntitlement_ProductNotInPlanIs403(t *testing.T) {
	rec, ran := serveEntitlement(&fakeChecker{products: []string{"ai-kit"}}, "other-product", entitledAccount)
	expectBlocked(t, rec, ran, http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
}

func TestSubEC23_RequireEntitlement_CheckerErrorIs500(t *testing.T) {
	rec, ran := serveEntitlement(&fakeChecker{err: errors.New("database is locked")}, "ai-kit", entitledAccount)
	expectBlocked(t, rec, ran, http.StatusInternalServerError, "INTERNAL_ERROR")
}
