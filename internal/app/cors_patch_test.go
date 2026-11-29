package app_test

import (
	"net/http"
	"testing"
)

func TestCORS_PreflightAllowsPatch(t *testing.T) {
	e := newEnv(t, withCORS(allowedOrigin))
	seller := e.newAccount()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))

	pre := e.do(http.MethodOptions, "/v1/presets/"+p.PresetID, "", nil,
		"Origin", allowedOrigin,
		"Access-Control-Request-Method", http.MethodPatch,
		"Access-Control-Request-Headers", "Authorization, Content-Type")
	if pre.Code != http.StatusNoContent || pre.Header.Get("Access-Control-Allow-Origin") != allowedOrigin {
		t.Fatalf("preflight = %d ACAO=%q, want 204 for %s", pre.Code, pre.Header.Get("Access-Control-Allow-Origin"), allowedOrigin)
	}
	methods := pre.Header.Get("Access-Control-Allow-Methods")
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if !headerHasToken(methods, m) {
			t.Errorf("Access-Control-Allow-Methods = %q, want %s", methods, m)
		}
	}

	actual := e.do(http.MethodPatch, "/v1/presets/"+p.PresetID, bearer(seller.Token), map[string]any{"title": "새 제목"}, "Origin", allowedOrigin)
	expectStatus(t, actual, http.StatusOK)
	if got := actual.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("PATCH Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
	}
}
