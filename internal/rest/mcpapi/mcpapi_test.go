package mcpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/rest/mcpapi"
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

func startServer(t *testing.T, logs *syncBuffer, tools ...mcpapi.ToolSpec) *httptest.Server {
	t.Helper()
	if logs == nil {
		logs = &syncBuffer{}
	}
	h := mcpapi.New(mcpapi.Config{
		Tools:  tools,
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if h == nil {
		t.Fatal("mcpapi.New returned nil")
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

// bearer adds an Authorization header that the handler must never log.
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
func captureTool(c *captured) mcpapi.ToolSpec {
	return mcpapi.ToolSpec{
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

// rawPostStatus sends one JSON-RPC body without the MCP client and returns the HTTP status.
func rawPostStatus(t *testing.T, ts *httptest.Server, body string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestAC14_ToolsList_VaultCheckWithRequiredSecrets(t *testing.T) {
	ctx := testCtx(t)
	cs := connect(t, ctx, startServer(t, nil, mcpapi.DiagTool()))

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
	cs := connect(t, ctx, startServer(t, nil, mcpapi.DiagTool()))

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

func TestEC19_VaultCheck_NoSecret_ToolError(t *testing.T) {
	ctx := testCtx(t)
	cs := connect(t, ctx, startServer(t, nil, mcpapi.DiagTool()))

	if res := callWithSecrets(t, ctx, cs, "vault_check", nil); !res.IsError {
		t.Fatalf("vault_check without a secret: IsError = false, content %+v", res.Content)
	}
}

func TestEC20_UndeclaredOrInvalidSecrets_Dropped(t *testing.T) {
	ctx := testCtx(t)
	c := &captured{}
	cs := connect(t, ctx, startServer(t, nil, mcpapi.DiagTool(), captureTool(c)))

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
	cs := connect(t, ctx, startServer(t, logs, mcpapi.DiagTool()))

	callWithSecrets(t, ctx, cs, "vault_check", map[string]any{diagSecret: value})

	out := logs.String()
	if strings.Contains(out, value) {
		t.Fatal("server log contains the secret value")
	}
	if strings.Contains(out, testToken) {
		t.Fatal("server log contains the bearer token")
	}
}

func TestAPI01_BodyOver64KiB_413(t *testing.T) {
	ts := startServer(t, nil, mcpapi.DiagTool())
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"pad":"` + strings.Repeat("a", 70<<10) + `"}}}`

	if status := rawPostStatus(t, ts, body); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", status)
	}
}

// serveDirect calls h.ServeHTTP with one JSON-RPC body, as the app router would.
func serveDirect(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEC21_ToolHandlerPanic_ToolErrorNoValueLogged(t *testing.T) {
	const (
		name  = "PANIC_KEY"
		value = "panic-secret-VALUE-4471"
	)
	logs := &syncBuffer{}
	h := mcpapi.New(mcpapi.Config{
		Tools: []mcpapi.ToolSpec{{
			Tool:            &mcp.Tool{Name: "test_panic", InputSchema: map[string]any{"type": "object"}},
			RequiredSecrets: []string{name},
			Handler: func(_ context.Context, _ *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error) {
				panic("boom " + secrets[name])
			},
		}},
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if h == nil {
		t.Fatal("mcpapi.New returned nil")
	}

	call := serveDirect(h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test_panic","arguments":{},"_meta":{"moadm/secrets":{"`+name+`":"`+value+`"}}}}`)
	if call.Code != http.StatusOK {
		t.Fatalf("tools/call status = %d, want 200; body = %s", call.Code, call.Body)
	}
	var rpc struct {
		Result *struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(call.Body.Bytes(), &rpc); err != nil || rpc.Result == nil || !rpc.Result.IsError {
		t.Errorf("tools/call body = %s, want a result with isError true", call.Body)
	}
	if strings.Contains(call.Body.String(), value) {
		t.Error("tools/call response contains the secret value")
	}
	if strings.Contains(logs.String(), value) {
		t.Error("server log contains the secret value")
	}

	if list := serveDirect(h, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`); list.Code != http.StatusOK {
		t.Fatalf("tools/list after the panic: status = %d, want 200; body = %s", list.Code, list.Body)
	}
}
