package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func serveHandler(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAC15_NewHandlerHealthz(t *testing.T) {
	h := newHandler(newTestDeps(t, e2eFrontendURL).deps)
	rec := serveHandler(h, http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK || !isStatusOK(rec.Body.Bytes()) {
		t.Errorf("healthz = %d %s, want 200 {\"status\":\"ok\"}", rec.Code, rec.Body.String())
	}
}

func TestAC16_NewHandlerCORS(t *testing.T) {
	for _, frontendURL := range []string{e2eFrontendURL, e2eFrontendURL + "/"} {
		t.Run(frontendURL, func(t *testing.T) {
			h := newHandler(newTestDeps(t, frontendURL).deps)

			pre := serveHandler(h, http.MethodOptions, "/api/v1/subscription",
				"Origin", e2eFrontendURL, "Access-Control-Request-Method", http.MethodDelete)
			if pre.Code != http.StatusNoContent {
				t.Errorf("preflight status = %d, want 204", pre.Code)
			}
			want := map[string]string{
				"Access-Control-Allow-Origin":  e2eFrontendURL,
				"Access-Control-Allow-Methods": "GET, POST, PATCH, DELETE",
				"Access-Control-Allow-Headers": "Authorization, Content-Type",
			}
			for key, value := range want {
				if got := pre.Header().Get(key); got != value {
					t.Errorf("preflight %s = %q, want %q", key, got, value)
				}
			}

			for _, path := range []string{"/healthz", "/api/v1/subscription"} {
				rec := serveHandler(h, http.MethodGet, path, "Origin", e2eFrontendURL)
				if got := rec.Header().Get("Access-Control-Allow-Origin"); got != e2eFrontendURL {
					t.Errorf("GET %s (status %d) Access-Control-Allow-Origin = %q, want %q", path, rec.Code, got, e2eFrontendURL)
				}
			}
		})
	}
}

func TestEC21_NewHandlerCORSOtherOrigin(t *testing.T) {
	h := newHandler(newTestDeps(t, e2eFrontendURL).deps)
	for name, headers := range map[string][]string{
		"other origin": {"Origin", "https://evil.example"},
		"no Origin":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			rec := serveHandler(h, http.MethodGet, "/healthz", headers...)
			if rec.Code != http.StatusOK || !isStatusOK(rec.Body.Bytes()) {
				t.Errorf("healthz = %d %s, want normal 200", rec.Code, rec.Body.String())
			}
			if names := corsHeaderNames(rec.Header()); len(names) != 0 {
				t.Errorf("CORS headers = %v, want none", names)
			}
		})
	}
}
