package middleware_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
)

func TestSR06_Recover_PanicIs500AndLogged(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom with a secret detail") })

	h := middleware.AccessLog(log)(middleware.Recover(log)(boom))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if body.Code != "INTERNAL_ERROR" {
		t.Errorf("code = %q, want INTERNAL_ERROR", body.Code)
	}
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Errorf("response body leaks the panic value: %s", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	found := false
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "http request") && strings.Contains(line, "path=/v1/panic") && strings.Contains(line, "status=500") {
			found = true
		}
	}
	if !found {
		t.Errorf("access log has no status=500 line for the panicking request; log = %q", logs.String())
	}
	if !strings.Contains(logs.String(), "boom with a secret detail") {
		t.Errorf("the panic cause is not in the server log; log = %q", logs.String())
	}
}

func TestSR06_SecurityHeaders_SetOnAnyHandler(t *testing.T) {
	statuses := []int{http.StatusOK, http.StatusUnauthorized, http.StatusNotFound}
	for _, status := range statuses {
		h := middleware.SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("status %d: X-Content-Type-Options = %q, want nosniff", status, got)
		}
	}
}
