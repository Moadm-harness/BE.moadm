package subscription_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/subscription"
)

// throughMiddleware runs RequireEntitlement for userID and reports whether the next handler ran.
func throughMiddleware(c subscription.EntitlementChecker, product, userID string) (*httptest.ResponseRecorder, bool) {
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = io.WriteString(w, "product api")
	})
	req := httptest.NewRequest(http.MethodGet, "/product", nil)
	req = req.WithContext(httpx.WithUserID(req.Context(), userID))
	rec := httptest.NewRecorder()
	subscription.RequireEntitlement(c, product)(next).ServeHTTP(rec, req)
	return rec, called
}

func TestAC13_ActiveSubscriptionGrantsAIKit(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))

	if got := e.products(t, "user-1"); got != `["ai-kit"]` {
		t.Errorf("products = %s, want [\"ai-kit\"]", got)
	}
	rec, called := throughMiddleware(e.svc, "ai-kit", "user-1")
	if !called || rec.Code != http.StatusOK || rec.Body.String() != "product api" {
		t.Errorf("next called = %v, status = %d, body = %q, want the product handler to run", called, rec.Code, rec.Body.String())
	}
}

func TestAC14_PastDueOrTrialingGrantsAIKit(t *testing.T) {
	for _, status := range []string{"past_due", "trialing"} {
		t.Run(status, func(t *testing.T) {
			e := newEnv(t)
			e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", status, monthlyPrice))
			if got := e.products(t, "user-1"); got != `["ai-kit"]` {
				t.Errorf("products = %s, want [\"ai-kit\"]", got)
			}
		})
	}
}

type failingChecker struct{}

func (failingChecker) EntitledProducts(context.Context, string) ([]string, error) {
	return nil, errors.New("database unavailable")
}

func TestEC17_NoValidSubscription(t *testing.T) {
	histories := map[string]func(t *testing.T, e *env){
		"no history": func(t *testing.T, e *env) { e.addUser(t, "user-1") },
		"canceled": func(t *testing.T, e *env) {
			e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "canceled", monthlyPrice))
		},
		"paused": func(t *testing.T, e *env) {
			e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "paused", monthlyPrice))
		},
	}
	for name, setup := range histories {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			setup(t, e)

			rec, called := throughMiddleware(e.svc, "ai-kit", "user-1")
			expectError(t, rec, http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
			if called {
				t.Error("product handler ran, want it blocked")
			}
			if got := e.products(t, "user-1"); got != "[]" {
				t.Errorf("products = %s, want []", got)
			}
		})
	}

	t.Run("checker error blocks the request", func(t *testing.T) {
		rec, called := throughMiddleware(failingChecker{}, "ai-kit", "user-1")
		expectError(t, rec, http.StatusInternalServerError, "INTERNAL")
		if called {
			t.Error("product handler ran, want it blocked")
		}
	})
}

func TestEC18_ProductNotInPlan(t *testing.T) {
	e := newEnv(t)
	e.seedUser(t, "user-1", paddleSub("sub_1", "user-1", "active", monthlyPrice))

	rec, called := throughMiddleware(e.svc, "other-product", "user-1")
	expectError(t, rec, http.StatusForbidden, "SUBSCRIPTION_REQUIRED")
	if called {
		t.Error("product handler ran, want it blocked")
	}
}
