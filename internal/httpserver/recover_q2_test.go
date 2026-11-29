package httpserver_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/httpserver"
)

const secretAuth = "Bearer mk_secret_value_must_not_be_logged"

func panicHandler(v any) http.Handler {
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(v) })
}

func TestHTTP_Q2_PanicReturnsInternalError(t *testing.T) {
	var logs bytes.Buffer
	h := httpserver.NewHandler(slog.New(slog.NewTextHandler(&logs, nil)), nil,
		httpserver.Mount{Pattern: "/mcp", Handler: panicHandler("boom: handler")})

	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", secretAuth)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if want := map[string]any{"error": "internal error"}; !reflect.DeepEqual(body, want) {
		t.Errorf("body = %v, want %v", body, want)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("body leaks panic value: %q", rec.Body.String())
	}

	out := logs.String()
	for _, want := range []string{"panic serving request", "boom: handler", "goroutine"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "mk_secret_value_must_not_be_logged") {
		t.Errorf("log contains the Authorization header value:\n%s", out)
	}
}

func TestHTTP_Q2_ErrAbortHandlerIsRepanicked(t *testing.T) {
	var logs bytes.Buffer
	h := httpserver.NewHandler(slog.New(slog.NewTextHandler(&logs, nil)), nil,
		httpserver.Mount{Pattern: "/mcp", Handler: panicHandler(http.ErrAbortHandler)})

	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	rec := httptest.NewRecorder()
	got := func() (v any) {
		defer func() { v = recover() }()
		h.ServeHTTP(rec, req)
		return nil
	}()

	err, ok := got.(error)
	if !ok || !errors.Is(err, http.ErrAbortHandler) {
		t.Fatalf("recovered %v, want http.ErrAbortHandler", got)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if strings.Contains(logs.String(), "panic serving request") {
		t.Errorf("ErrAbortHandler was logged as a panic:\n%s", logs.String())
	}
}
