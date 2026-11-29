package app_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMCPDiscovery_AC08(t *testing.T) {
	e := newEnv(t)

	challenge := expectBearerChallenge(t, e.rawMCP(t, ""))

	m := resourceMetaRe.FindStringSubmatch(challenge)
	if m == nil || !strings.HasPrefix(m[1], publicBaseURL+"/.well-known/oauth-protected-resource") {
		t.Fatalf("WWW-Authenticate = %q, want resource_metadata under %s/.well-known/oauth-protected-resource", challenge, publicBaseURL)
	}
	metaURL, err := url.Parse(m[1])
	if err != nil {
		t.Fatalf("parse resource_metadata: %v", err)
	}
	pr := e.request(t, http.MethodGet, metaURL.Path, nil, "")
	if pr.status != http.StatusOK {
		t.Fatalf("protected resource metadata: %s", pr)
	}
	var resource struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	pr.decode(t, &resource)
	if resource.Resource != publicBaseURL+"/mcp" || !slices.Contains(resource.AuthorizationServers, publicBaseURL) {
		t.Fatalf("protected resource metadata = %+v, want resource %s/mcp and authorization server %s", resource, publicBaseURL, publicBaseURL)
	}
	as := e.request(t, http.MethodGet, "/.well-known/oauth-authorization-server", nil, "")
	if as.status != http.StatusOK {
		t.Fatalf("authorization server metadata: %s", as)
	}
	var meta struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		RegistrationEndpoint  string `json:"registration_endpoint"`
	}
	as.decode(t, &meta)
	if meta.AuthorizationEndpoint != publicBaseURL+"/oauth/authorize" ||
		meta.TokenEndpoint != publicBaseURL+"/oauth/token" ||
		meta.RegistrationEndpoint != publicBaseURL+"/oauth/register" {
		t.Fatalf("authorization server metadata = %+v, want the authorize, token and register endpoints of %s", meta, publicBaseURL)
	}
}

func TestRegisterClient_AC09(t *testing.T) {
	e := newEnv(t)

	r := e.request(t, http.MethodPost, "/oauth/register",
		map[string]any{"redirect_uris": []string{redirectURI}, "client_name": "Test MCP Client"}, "")

	if r.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; %s", r.status, r)
	}
	if id, _ := r.object(t)["client_id"].(string); id == "" {
		t.Fatalf("client_id is empty; %s", r)
	}
}

func TestAuthorize_AC10(t *testing.T) {
	e := newEnv(t)
	clientID := e.registerClient(t)

	r := e.authorize(t, authorizeQuery(clientID, redirectURI))

	if r.status != http.StatusFound {
		t.Fatalf("status = %d, want 302; %s", r.status, r)
	}
	loc, err := url.Parse(r.header.Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	if withoutQuery(loc) != feBaseURL+"/oauth/consent" || loc.Query().Get("request_id") == "" {
		t.Fatalf("Location = %q, want %s/oauth/consent?request_id=...", loc, feBaseURL)
	}
}

func TestAuthorizeDecision_AC11(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	requestID := e.startAuthorization(t, e.registerClient(t))

	u := redirectURL(t, e.decide(t, s.access, requestID, true))

	if withoutQuery(u) != redirectURI {
		t.Fatalf("redirect_url = %q, want the registered %s", u, redirectURI)
	}
	if u.Query().Get("code") == "" || u.Query().Get("state") != testState {
		t.Fatalf("redirect_url = %q, want code and state=%s", u, testState)
	}
}

func TestAuthorizeRequestInfo_AC11(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	requestID := e.startAuthorization(t, e.registerClient(t))

	r := e.request(t, http.MethodGet, "/oauth/authorize/requests/"+url.PathEscape(requestID), nil, s.access)

	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200; %s", r.status, r)
	}
	var body struct {
		RequestID    string `json:"request_id"`
		ClientName   string `json:"client_name"`
		RedirectHost string `json:"redirect_host"`
		Scope        string `json:"scope"`
	}
	r.decode(t, &body)
	registered, err := url.Parse(redirectURI)
	if err != nil {
		t.Fatalf("parse redirect URI: %v", err)
	}
	if body.RequestID != requestID || body.ClientName != "Test MCP Client" ||
		body.RedirectHost != registered.Host || body.Scope != "mcp" {
		t.Fatalf("request info = %+v, want request_id %s, client_name Test MCP Client, redirect_host %s, scope mcp; %s",
			body, requestID, registered.Host, r)
	}
}

func TestTokenExchange_AC12(t *testing.T) {
	t.Run("access 1시간과 refresh를 돌려준다", func(t *testing.T) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		clientID := e.registerClient(t)
		code := e.approvedCode(t, s.access, clientID)

		b := decodeTokens(t, e.exchangeCode(t, clientID, code, pkceVerifier))

		if b.ExpiresIn != 3600 {
			t.Errorf("expires_in = %d, want 3600", b.ExpiresIn)
		}
		if !strings.EqualFold(b.TokenType, "Bearer") {
			t.Errorf("token_type = %q, want Bearer", b.TokenType)
		}
	})

	t.Run("refresh는 30일 안에는 쓸 수 있다", func(t *testing.T) {
		e := newEnv(t)
		m := e.mcpLogin(t, e.login(t, "a@example.com"))
		e.clock.Advance(30*24*time.Hour - time.Second)

		decodeTokens(t, e.refreshMCP(t, m.clientID, m.refresh))
	})

	t.Run("refresh는 30일이 지나면 invalid_grant", func(t *testing.T) {
		e := newEnv(t)
		m := e.mcpLogin(t, e.login(t, "a@example.com"))
		e.clock.Advance(30 * 24 * time.Hour)

		expectError(t, e.refreshMCP(t, m.clientID, m.refresh), http.StatusBadRequest, "invalid_grant")
	})
}

func TestAuthorize_EC17(t *testing.T) {
	e := newEnv(t)
	clientID := e.registerClient(t)

	r := e.authorize(t, authorizeQuery(clientID, "http://127.0.0.1:33418/other"))

	expectError(t, r, http.StatusBadRequest, "invalid_request")
	if loc := r.header.Get("Location"); loc != "" {
		t.Fatalf("Location = %q, want no redirect", loc)
	}
}

func TestTokenExchange_EC18(t *testing.T) {
	wrongVerifier := strings.Repeat("w", 50)
	setup := func(t *testing.T) (*env, string, string) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		clientID := e.registerClient(t)
		return e, clientID, e.approvedCode(t, s.access, clientID)
	}

	t.Run("잘못된 code_verifier", func(t *testing.T) {
		e, clientID, code := setup(t)
		expectError(t, e.exchangeCode(t, clientID, code, wrongVerifier), http.StatusBadRequest, "invalid_grant")
	})

	t.Run("재사용한 code", func(t *testing.T) {
		e, clientID, code := setup(t)
		decodeTokens(t, e.exchangeCode(t, clientID, code, pkceVerifier))
		expectError(t, e.exchangeCode(t, clientID, code, pkceVerifier), http.StatusBadRequest, "invalid_grant")
	})

	t.Run("만료된 code", func(t *testing.T) {
		e, clientID, code := setup(t)
		e.clock.Advance(time.Minute)
		expectError(t, e.exchangeCode(t, clientID, code, pkceVerifier), http.StatusBadRequest, "invalid_grant")
	})

	t.Run("PKCE 실패 뒤 같은 code는 소비되어 다시 쓸 수 없다", func(t *testing.T) {
		e, clientID, code := setup(t)
		expectError(t, e.exchangeCode(t, clientID, code, wrongVerifier), http.StatusBadRequest, "invalid_grant")
		expectError(t, e.exchangeCode(t, clientID, code, pkceVerifier), http.StatusBadRequest, "invalid_grant")
	})
}

func TestAuthorizeDecision_EC19(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	requestID := e.startAuthorization(t, e.registerClient(t))

	u := redirectURL(t, e.decide(t, s.access, requestID, false))

	q := u.Query()
	if withoutQuery(u) != redirectURI || q.Get("error") != "access_denied" || q.Get("state") != testState || q.Get("code") != "" {
		t.Fatalf("redirect_url = %q, want %s with error=access_denied, state=%s and no code", u, redirectURI, testState)
	}
}

func TestAuthorizeRequest_EC20(t *testing.T) {
	t.Run("없는 request_id 조회", func(t *testing.T) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		expectError(t, e.request(t, http.MethodGet, "/oauth/authorize/requests/unknown-request", nil, s.access), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("없는 request_id 결정", func(t *testing.T) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		expectError(t, e.decide(t, s.access, "unknown-request", true), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("만료된 request_id 조회와 결정", func(t *testing.T) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		requestID := e.startAuthorization(t, e.registerClient(t))
		e.clock.Advance(10 * time.Minute)
		expectError(t, e.request(t, http.MethodGet, "/oauth/authorize/requests/"+requestID, nil, s.access), http.StatusNotFound, "NOT_FOUND")
		expectError(t, e.decide(t, s.access, requestID, true), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("JWT 없이 결정", func(t *testing.T) {
		e := newEnv(t)
		requestID := e.startAuthorization(t, e.registerClient(t))
		expectError(t, e.decide(t, "", requestID, true), http.StatusUnauthorized, "UNAUTHORIZED")
	})
}
