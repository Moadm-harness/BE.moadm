package integrationtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/rest/mcpapi"
	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
	"github.com/Moadm-harness/BE.moadm/internal/vaultmcp"
)

const (
	testPW     = "correct-horse-1"
	acctToken  = "acct-token-INTEGRATION-1"
	diagSecret = "MOADM_DIAG_SECRET"
	diagValue  = "diag-VALUE-integration-9"
)

var localTools = []string{"vault_get_secret", "vault_list_secrets"}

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

// recorder notes the Authorization header and JSON-RPC method of each request.
type recorder struct {
	mu      sync.Mutex
	auths   []string
	methods []string
}

func (r *recorder) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		var msg struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &msg)
		r.mu.Lock()
		r.auths = append(r.auths, req.Header.Get("Authorization"))
		r.methods = append(r.methods, msg.Method)
		r.mu.Unlock()
		next.ServeHTTP(w, req)
	})
}

func (r *recorder) count(method string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, m := range r.methods {
		if method == "" || m == method {
			n++
		}
	}
	return n
}

func (r *recorder) authHeaders() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.auths...)
}

type capture struct {
	mu     sync.Mutex
	values []string
}

func (c *capture) last() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.values) == 0 {
		return ""
	}
	return c.values[len(c.values)-1]
}

type stack struct {
	t    *testing.T
	ctx  context.Context
	dir  string
	v    *vault.Vault
	fake *prompt.Fake
	rec  *recorder
	capt *capture
	logs *syncBuffer
	ts   *httptest.Server
	cs   *mcp.ClientSession
}

// fakeKeys accepts only acctToken, as the server's account-key check would for one issued key.
type fakeKeys struct{}

func (fakeKeys) AuthenticateKey(_ context.Context, key string) (string, error) {
	if key != acctToken {
		return "", usecase.ErrInvalidAccountKey
	}
	return "account-integration-1", nil
}

// newStack starts the MCP handler behind the account-key middleware over httptest. The vault is not initialized yet.
func newStack(t *testing.T, answers ...prompt.Answer) *stack {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	s := &stack{t: t, ctx: ctx, dir: t.TempDir(), fake: prompt.NewFake(answers...), rec: &recorder{}, capt: &capture{}, logs: &syncBuffer{}}
	s.v = vault.Open(vault.Options{Dir: s.dir, ScryptLogN: 10, Now: time.Now})

	log := slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := mcpapi.New(mcpapi.Config{
		Tools:  []mcpapi.ToolSpec{mcpapi.DiagTool(), captureTool(s.capt)},
		Logger: log,
	})
	if h == nil {
		t.Fatal("mcpapi.New returned nil")
	}
	s.ts = httptest.NewServer(s.rec.wrap(middleware.RequireAccountKey(fakeKeys{}, log)(h)))
	t.Cleanup(s.ts.Close)
	return s
}

// captureTool requires the diag secret and records the value the server received.
func captureTool(c *capture) mcpapi.ToolSpec {
	return mcpapi.ToolSpec{
		Tool:            &mcp.Tool{Name: "test_capture", InputSchema: map[string]any{"type": "object"}},
		RequiredSecrets: []string{diagSecret},
		Handler: func(_ context.Context, _ *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error) {
			c.mu.Lock()
			c.values = append(c.values, secrets[diagSecret])
			c.mu.Unlock()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "captured"}}}, nil
		},
	}
}

func (s *stack) initVault() {
	s.t.Helper()
	if err := s.v.Init(testPW); err != nil {
		s.t.Fatalf("Init: %v", err)
	}
}

func (s *stack) set(name, value string) {
	s.t.Helper()
	if err := s.v.Set(name, value); err != nil {
		s.t.Fatalf("Set: %v", err)
	}
}

func (s *stack) allow(name string) {
	s.t.Helper()
	if err := s.v.RemoteAllow(testPW, name); err != nil {
		s.t.Fatalf("RemoteAllow: %v", err)
	}
}

func (s *stack) login(url string) {
	s.t.Helper()
	if err := s.v.Login(testPW, url, acctToken); err != nil {
		s.t.Fatalf("Login(%s): %v", url, err)
	}
}

// ready sets up an initialized, logged-in vault with an allowed diag secret.
func (s *stack) ready() {
	s.t.Helper()
	s.initVault()
	s.set(diagSecret, diagValue)
	s.allow(diagSecret)
	s.login(s.ts.URL)
}

// startMCP runs the local MCP server with the real HTTP dialer over an in-memory transport.
func (s *stack) startMCP() {
	s.t.Helper()
	dial := vaultmcp.NewHTTPDialer()
	if dial == nil {
		s.t.Fatal("NewHTTPDialer returned nil")
	}
	srv := vaultmcp.New(s.ctx, vaultmcp.Deps{
		Vault: s.v,
		Guard: &access.Guard{
			Vault: s.v, Prompter: s.fake, Audit: audit.NewFileLogger(s.dir), Now: time.Now, Stderr: io.Discard,
		},
		Dial:           dial,
		ListWait:       5 * time.Second,
		PromptCooldown: 30 * time.Second,
		Now:            time.Now,
	})
	if srv == nil {
		s.t.Fatal("vaultmcp.New returned nil")
	}
	s.t.Cleanup(func() { _ = srv.Close() })
	ms := srv.MCP()
	if ms == nil {
		s.t.Fatal("Server.MCP returned nil")
	}
	ct, st := mcp.NewInMemoryTransports()
	ss, err := ms.Connect(s.ctx, st, nil)
	if err != nil {
		s.t.Fatalf("server connect: %v", err)
	}
	s.t.Cleanup(func() { _ = ss.Close() })
	s.cs, err = mcp.NewClient(&mcp.Implementation{Name: "ai-tool", Version: "0"}, nil).Connect(s.ctx, ct, nil)
	if err != nil {
		s.t.Fatalf("client connect: %v", err)
	}
	s.t.Cleanup(func() { _ = s.cs.Close() })
}

func (s *stack) toolNames() []string {
	s.t.Helper()
	res, err := s.cs.ListTools(s.ctx, nil)
	if err != nil {
		s.t.Fatalf("tools/list: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func (s *stack) call(name string, args map[string]any) *mcp.CallToolResult {
	s.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := s.cs.CallTool(s.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		s.t.Fatalf("tools/call %s: %v", name, err)
	}
	return res
}

type listOut struct {
	Secrets []struct {
		Name          string `json:"name"`
		RemoteAllowed bool   `json:"remoteAllowed"`
	} `json:"secrets"`
	Remote struct {
		Connected bool   `json:"connected"`
		Reason    string `json:"reason"`
		Hint      string `json:"hint"`
	} `json:"remote"`
}

func resultJSON(res *mcp.CallToolResult) []byte {
	if res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		return b
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return []byte(tc.Text)
		}
	}
	return nil
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func rawResult(res *mcp.CallToolResult) string {
	b, _ := json.Marshal(res)
	return string(b)
}

func (s *stack) listSecrets() listOut {
	s.t.Helper()
	res := s.call("vault_list_secrets", nil)
	var out listOut
	if res.IsError || json.Unmarshal(resultJSON(res), &out) != nil {
		s.t.Fatalf("vault_list_secrets = IsError %v, %s", res.IsError, resultJSON(res))
	}
	return out
}

func (s *stack) calls() int { return len(s.fake.Calls()) }

func contains(list []string, v string) bool {
	for _, e := range list {
		if e == v {
			return true
		}
	}
	return false
}

// logLines returns each access.log line as a flat list of its string values.
func (s *stack) logLines() [][]string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, "access.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m any
		if json.Unmarshal([]byte(line), &m) != nil {
			s.t.Fatalf("access.log line is not JSON: %q", line)
		}
		var vals []string
		flatten(m, &vals)
		out = append(out, vals)
	}
	return out
}

func flatten(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case []any:
		for _, e := range x {
			flatten(e, out)
		}
	case map[string]any:
		for _, e := range x {
			flatten(e, out)
		}
	}
}

func hasAll(vals []string, want ...string) bool {
	for _, w := range want {
		if !contains(vals, w) {
			return false
		}
	}
	return true
}

func (s *stack) logHas(want ...string) bool {
	for _, l := range s.logLines() {
		if hasAll(l, want...) {
			return true
		}
	}
	return false
}
