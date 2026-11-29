package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

const allowedOrigin = "http://localhost:3000"

func innerHandler(status int, called *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*called = true
		w.Header().Set("X-Inner", "yes")
		w.WriteHeader(status)
	})
}

func corsHeaders(h http.Header) []string {
	var found []string
	for key := range h {
		if strings.HasPrefix(strings.ToLower(key), "access-control-") {
			found = append(found, key)
		}
	}
	return found
}

func TestAC16_CORSAllowedOrigin(t *testing.T) {
	t.Run("preflight", func(t *testing.T) {
		called := false
		h := httpx.CORS(allowedOrigin)(innerHandler(http.StatusOK, &called))
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/subscription", nil)
		req.Header.Set("Origin", allowedOrigin)
		req.Header.Set("Access-Control-Request-Method", http.MethodPatch)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("status = %d, want 204", rec.Code)
		}
		want := map[string]string{
			"Access-Control-Allow-Origin":  allowedOrigin,
			"Access-Control-Allow-Methods": "GET, POST, PATCH, DELETE",
			"Access-Control-Allow-Headers": "Authorization, Content-Type",
		}
		for key, value := range want {
			if got := rec.Header().Get(key); got != value {
				t.Errorf("%s = %q, want %q", key, got, value)
			}
		}
		if called {
			t.Error("preflight reached the inner handler, want the middleware to answer it")
		}
	})

	for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
		t.Run("actual request "+http.StatusText(status), func(t *testing.T) {
			called := false
			h := httpx.CORS(allowedOrigin)(innerHandler(status, &called))
			req := httptest.NewRequest(http.MethodGet, "/api/v1/plans", nil)
			req.Header.Set("Origin", allowedOrigin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if !called || rec.Code != status {
				t.Errorf("inner called = %v, status = %d, want true, %d", called, rec.Code, status)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
			}
		})
	}
}

func TestEC21_CORSOtherOriginOrNoOrigin(t *testing.T) {
	cases := []struct {
		name      string
		method    string
		origin    string
		preflight bool
	}{
		{"other origin GET", http.MethodGet, "https://evil.example", false},
		{"no Origin GET", http.MethodGet, "", false},
		{"other origin preflight", http.MethodOptions, "https://evil.example", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			h := httpx.CORS(allowedOrigin)(innerHandler(http.StatusOK, &called))
			req := httptest.NewRequest(tc.method, "/api/v1/plans", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.preflight {
				req.Header.Set("Access-Control-Request-Method", http.MethodGet)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if !called || rec.Header().Get("X-Inner") != "yes" {
				t.Error("request did not reach the inner handler, want normal processing")
			}
			if found := corsHeaders(rec.Header()); len(found) != 0 {
				t.Errorf("CORS headers = %v, want none", found)
			}
		})
	}

	t.Run("allowed origin never uses wildcard or credentials", func(t *testing.T) {
		called := false
		h := httpx.CORS(allowedOrigin)(innerHandler(http.StatusOK, &called))
		req := httptest.NewRequest(http.MethodGet, "/api/v1/plans", nil)
		req.Header.Set("Origin", allowedOrigin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if !called {
			t.Fatal("request did not reach the inner handler")
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got == "*" || got == "" {
			t.Errorf("Access-Control-Allow-Origin = %q, want the exact allowed origin", got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
			t.Errorf("Access-Control-Allow-Credentials = %q, want absent", got)
		}
	})
}
