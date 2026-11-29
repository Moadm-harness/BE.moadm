package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/server"
)

const (
	testToken  = "account-token-SECRET-777"
	diagSecret = "MOADM_DIAG_SECRET"
	metaKey    = "moadm/secrets"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func startServer(t *testing.T, logs *syncBuffer, tools ...server.ToolSpec) *httptest.Server {
	t.Helper()
	if logs == nil {
		logs = &syncBuffer{}
	}
	h := server.New(server.Config{
		Verifier: server.StaticTokenVerifier(testToken),
		Tools:    tools,
		Logger:   slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if h == nil {
		t.Fatal("server.New returned nil")
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

func connect(t *testing.T, ctx context.Context, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	tr := &mcp.StreamableClientTransport{
		Endpoint:             ts.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: bearer{testToken, http.DefaultTransport}},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, tr, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callWithSecrets(t *testing.T, ctx context.Context, cs *mcp.ClientSession, tool string, secrets map[string]any) *mcp.CallToolResult {
	t.Helper()
	p := &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}}
	if secrets != nil {
		p.Meta = mcp.Meta{metaKey: secrets}
	}
	res, err := cs.CallTool(ctx, p)
	if err != nil {
		t.Fatalf("CallTool(%s): %v", tool, err)
	}
	return res
}

// receivedNames reads receivedSecretNames from structured content or the JSON text content.
func receivedNames(t *testing.T, res *mcp.CallToolResult) []string {
	t.Helper()
	var out struct {
		ReceivedSecretNames []string `json:"receivedSecretNames"`
	}
	var raw []byte
	if res.StructuredContent != nil {
		raw, _ = json.Marshal(res.StructuredContent)
	} else {
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				raw = []byte(tc.Text)
				break
			}
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("result has no receivedSecretNames: %s", raw)
	}
	return out.ReceivedSecretNames
}

type captured struct {
	mu      sync.Mutex
	calls   int
	secrets map[string]string
	meta    mcp.Meta
}

// captureTool requires A_KEY and records what its handler receives.
func captureTool(c *captured) server.ToolSpec {
	return server.ToolSpec{
		Tool:            &mcp.Tool{Name: "test_capture", InputSchema: map[string]any{"type": "object"}},
		RequiredSecrets: []string{"A_KEY"},
		Handler: func(_ context.Context, req *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.calls++
			c.secrets = secrets
			if req != nil && req.Params != nil {
				c.meta = req.Params.Meta
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
		},
	}
}

func rawPost(t *testing.T, ts *httptest.Server, authz string, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestAC14_ToolsList_VaultCheckWithRequiredSecrets(t *testing.T) {
	ctx := testCtx(t)
	cs := connect(t, ctx, startServer(t, nil, server.DiagTool()))

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "vault_check" {
			continue
		}
		req, _ := json.Marshal(tool.Meta["moadm/requiredSecrets"])
		var names []string
		if err := json.Unmarshal(req, &names); err != nil || len(names) != 1 || names[0] != diagSecret {
			t.Fatalf("moadm/requiredSecrets = %s, want [%q]", req, diagSecret)
		}
		return
	}
	t.Fatalf("tools/list has no vault_check: %+v", res.Tools)
}

func TestAC13_VaultCheck_ReturnsNamesWithoutValues(t *testing.T) {
	const value = "diag-value-SHOULD-NOT-RETURN"
	ctx := testCtx(t)
	cs := connect(t, ctx, startServer(t, nil, server.DiagTool()))

	res := callWithSecrets(t, ctx, cs, "vault_check", map[string]any{diagSecret: value})
	if res.IsError {
		t.Fatalf("vault_check returned a tool error: %+v", res.Content)
	}
	names := receivedNames(t, res)
	if len(names) != 1 || names[0] != diagSecret {
		t.Fatalf("receivedSecretNames = %v", names)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), value) {
		t.Fatal("vault_check result contains the secret value")
	}
}

func TestEC18_StaticTokenVerifier(t *testing.T) {
	verify := server.StaticTokenVerifier(testToken)
	if verify == nil {
		t.Fatal("StaticTokenVerifier returned nil")
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)

	info, err := verify(context.Background(), testToken, req)
	if err != nil || info == nil {
		t.Fatalf("valid token: %v, %v", info, err)
	}
	if !info.Expiration.After(time.Now()) {
		t.Fatalf("Expiration = %v, want in the future", info.Expiration)
	}
	for _, bad := range []string{"", "wrong", testToken + "x"} {
		if _, err := verify(context.Background(), bad, req); !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("token %q: err = %v, want auth.ErrInvalidToken", bad, err)
		}
	}
}

func TestEC18_MissingOrWrongBearer_401NoSecretHandling(t *testing.T) {
	c := &captured{}
	ts := startServer(t, nil, server.DiagTool(), captureTool(c))
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`
	callBody := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"test_capture","arguments":{},"_meta":{"moadm/secrets":{"A_KEY":"v"}}}}`

	for _, tt := range []struct{ name, authz, body string }{
		{"no header / initialize", "", initBody},
		{"wrong token / initialize", "Bearer wrong-token", initBody},
		{"no header / tools/call", "", callBody},
		{"wrong token / tools/call", "Bearer wrong-token", callBody},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if resp := rawPost(t, ts, tt.authz, tt.body); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
		})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls != 0 {
		t.Fatalf("tool handler ran %d times without a valid token", c.calls)
	}
}

func TestEC19_VaultCheck_NoSecret_ToolError(t *testing.T) {
	ctx := testCtx(t)
	cs := connect(t, ctx, startServer(t, nil, server.DiagTool()))

	if res := callWithSecrets(t, ctx, cs, "vault_check", nil); !res.IsError {
		t.Fatalf("vault_check without a secret: IsError = false, content %+v", res.Content)
	}
}

func TestEC20_UndeclaredOrInvalidSecrets_Dropped(t *testing.T) {
	ctx := testCtx(t)
	c := &captured{}
	cs := connect(t, ctx, startServer(t, nil, server.DiagTool(), captureTool(c)))

	t.Run("vault_check drops undeclared name", func(t *testing.T) {
		res := callWithSecrets(t, ctx, cs, "vault_check", map[string]any{diagSecret: "v1", "OTHER_KEY": "v2"})
		names := receivedNames(t, res)
		if len(names) != 1 || names[0] != diagSecret {
			t.Fatalf("receivedSecretNames = %v, want only %s", names, diagSecret)
		}
	})

	tests := []struct {
		name    string
		secrets map[string]any
		want    map[string]string
	}{
		{"undeclared name dropped", map[string]any{"A_KEY": "va", "B_KEY": "vb"}, map[string]string{"A_KEY": "va"}},
		{"non-string value dropped", map[string]any{"A_KEY": 123}, map[string]string{}},
		{"value over 8192 bytes dropped", map[string]any{"A_KEY": strings.Repeat("x", 8193)}, map[string]string{}},
		{"value of 8192 bytes kept", map[string]any{"A_KEY": strings.Repeat("x", 8192)}, map[string]string{"A_KEY": strings.Repeat("x", 8192)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c.mu.Lock()
			c.calls, c.secrets, c.meta = 0, nil, nil
			c.mu.Unlock()

			callWithSecrets(t, ctx, cs, "test_capture", tt.secrets)
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.calls != 1 {
				t.Fatalf("handler calls = %d, want 1", c.calls)
			}
			if len(c.secrets) != len(tt.want) {
				t.Fatalf("handler secrets has %d names, want %d", len(c.secrets), len(tt.want))
			}
			for k, v := range tt.want {
				if c.secrets[k] != v {
					t.Fatalf("handler secret %s has %d bytes, want %d", k, len(c.secrets[k]), len(v))
				}
			}
			if _, ok := c.meta[metaKey]; ok {
				t.Fatal("handler request still has _meta moadm/secrets")
			}
		})
	}
}

func TestEC21_Logs_HaveNoSecretValueOrToken(t *testing.T) {
	const value = "log-secret-VALUE-9931"
	ctx := testCtx(t)
	logs := &syncBuffer{}
	ts := startServer(t, logs, server.DiagTool())
	cs := connect(t, ctx, ts)

	callWithSecrets(t, ctx, cs, "vault_check", map[string]any{diagSecret: value})
	rawPost(t, ts, "Bearer "+testToken+"-bad", `{"jsonrpc":"2.0","id":9,"method":"tools/list"}`)

	out := logs.String()
	if strings.Contains(out, value) {
		t.Fatal("server log contains the secret value")
	}
	if strings.Contains(out, testToken) {
		t.Fatal("server log contains the bearer token")
	}
}

func TestAPI01_BodyOver256KiB_413(t *testing.T) {
	ts := startServer(t, nil, server.DiagTool())
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"pad":"` + strings.Repeat("a", 300<<10) + `"}}}`

	if resp := rawPost(t, ts, "Bearer "+testToken, body); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
}
