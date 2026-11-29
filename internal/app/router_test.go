package app_test

import (
	"net/http"
	"strings"
	"testing"
)

const allowedOrigin = "https://app.example.com"

func headerHasToken(value, token string) bool {
	for _, part := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func preflight(e *testEnv, path, origin string) *response {
	return e.do(http.MethodOptions, path, "", nil,
		"Origin", origin,
		"Access-Control-Request-Method", http.MethodPost,
		"Access-Control-Request-Headers", "Authorization, Content-Type")
}

func TestAC27_CORS_AllowedOrigin(t *testing.T) {
	e := newEnv(t, withCORS(allowedOrigin))
	acc := e.newAccount()

	pre := preflight(e, "/v1/kits", allowedOrigin)
	if pre.Code != http.StatusNoContent {
		t.Errorf("preflight status = %d, want 204", pre.Code)
	}
	if got := pre.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("preflight Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
	}
	allowHeaders := pre.Header.Get("Access-Control-Allow-Headers")
	if !headerHasToken(allowHeaders, "Authorization") || !headerHasToken(allowHeaders, "Content-Type") {
		t.Errorf("Access-Control-Allow-Headers = %q, want Authorization and Content-Type", allowHeaders)
	}

	actual := e.do(http.MethodGet, "/v1/survey", bearer(acc.Token), nil, "Origin", allowedOrigin)
	expectStatus(t, actual, http.StatusOK)
	if got := actual.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("actual Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
	}
}

func TestAC29_Healthz(t *testing.T) {
	e := newEnv(t)
	r := e.do(http.MethodGet, "/healthz", "", nil)
	expectStatus(t, r, http.StatusOK)
	if !jsonEqual(t, r.Body, []byte(`{"status":"ok"}`)) {
		t.Errorf("body = %s, want {\"status\":\"ok\"}", r.Body)
	}
}

func TestEC37_CORS_Rejected(t *testing.T) {
	t.Run("cors_on_disallowed_origin", func(t *testing.T) {
		e := newEnv(t, withCORS(allowedOrigin))
		r := preflight(e, "/v1/kits", "https://evil.example.com")
		if r.Code != http.StatusNoContent || r.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("response = %d ACAO=%q, want 204 without Access-Control-Allow-Origin", r.Code, r.Header.Get("Access-Control-Allow-Origin"))
		}
	})
	t.Run("cors_on_remote_path", func(t *testing.T) {
		e := newEnv(t, withCORS(allowedOrigin))
		r := preflight(e, "/v1/remote/kits/"+missingKitID, allowedOrigin)
		if r.Code != http.StatusNoContent || r.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("response = %d ACAO=%q, want 204 without Access-Control-Allow-Origin", r.Code, r.Header.Get("Access-Control-Allow-Origin"))
		}
	})
	t.Run("cors_off_options", func(t *testing.T) {
		e := newEnv(t)
		expectError(t, preflight(e, "/v1/kits", allowedOrigin), http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
	})
}

func TestEC39_Router_NotFoundAndMethodNotAllowed(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	auth := bearer(acc.Token)
	notFound := []struct{ method, path string }{
		{http.MethodGet, "/v1/unknown"},
		{http.MethodGet, "/v1/survey/"},
		{http.MethodGet, "/v1/kits/"},
	}
	for _, tc := range notFound {
		t.Run("not_found "+tc.path, func(t *testing.T) {
			expectError(t, e.do(tc.method, tc.path, auth, nil), http.StatusNotFound, "NOT_FOUND")
		})
	}
	methodNotAllowed := []struct{ method, path, allow string }{
		{http.MethodPost, "/v1/kits/" + missingKitID, http.MethodGet},
		{http.MethodDelete, "/v1/auth/login", http.MethodPost},
	}
	for _, tc := range methodNotAllowed {
		t.Run("method_not_allowed "+tc.method+" "+tc.path, func(t *testing.T) {
			r := e.do(tc.method, tc.path, auth, nil)
			expectError(t, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
			if !headerHasToken(r.Header.Get("Allow"), tc.allow) {
				t.Errorf("Allow = %q, want it to contain %s", r.Header.Get("Allow"), tc.allow)
			}
		})
	}
	t.Run("kits_preview_get", func(t *testing.T) {
		expectError(t, e.do(http.MethodGet, "/v1/kits/preview", auth, nil), http.StatusNotFound, "KIT_NOT_FOUND")
	})
}

func TestEC40_Logs_NoSecrets(t *testing.T) {
	logs := &syncBuffer{}
	e := newEnv(t, withLogs(logs))
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	rotated := e.rotateKey(acc)

	out := logs.String()
	if !strings.Contains(out, "/v1/auth/signup") {
		t.Fatalf("access log has no request path; log = %q", out)
	}
	secrets := map[string]string{
		"password":       testPassword,
		"jwt":            acc.Token,
		"bearer_header":  "Bearer ",
		"connection_key": key,
		"rotated_key":    rotated,
	}
	for name, secret := range secrets {
		if strings.Contains(out, secret) {
			t.Errorf("log contains the %s", name)
		}
	}
}
