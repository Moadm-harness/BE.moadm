package vaultmcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	testPW     = "correct-horse-1"
	testServer = "https://moadm.example.com"
	testAcct   = "acct-key-0123456789"
	newServer  = "https://new.example.com"
	newAcct    = "acct-key-new-999"
	diagSecret = "MOADM_DIAG_SECRET"
	diagValue  = "diag-VALUE-5521-secret"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type dialCall struct{ url, key string }

type remoteCall struct {
	name    string
	args    json.RawMessage
	secrets map[string]string
}

// fakeRemote is a scripted RemoteDialer and its sessions.
type fakeRemote struct {
	mu          sync.Mutex
	tools       []*mcp.Tool
	dialErr     error
	dialBlock   chan struct{}
	dialAborted chan struct{}
	abortOnce   sync.Once
	callErr     error
	dials       []dialCall
	calls       []remoteCall
	closed      int
}

func checkTool(name string, required ...string) *mcp.Tool {
	req := make([]any, len(required))
	for i, r := range required {
		req[i] = r
	}
	return &mcp.Tool{
		Name:        name,
		InputSchema: map[string]any{"type": "object"},
		Meta:        mcp.Meta{"moadm/requiredSecrets": req},
	}
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{tools: []*mcp.Tool{checkTool("vault_check", diagSecret)}, dialAborted: make(chan struct{})}
}

func (f *fakeRemote) set(fn func(f *fakeRemote)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeRemote) Dial(ctx context.Context, serverURL, accountKey string) (RemoteSession, error) {
	f.mu.Lock()
	f.dials = append(f.dials, dialCall{serverURL, accountKey})
	block, err := f.dialBlock, f.dialErr
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			f.abortOnce.Do(func() { close(f.dialAborted) })
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return &fakeSession{f: f}, nil
}

func (f *fakeRemote) dialList() []dialCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]dialCall(nil), f.dials...)
}

func (f *fakeRemote) callList() []remoteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]remoteCall(nil), f.calls...)
}

type fakeSession struct{ f *fakeRemote }

func (s *fakeSession) ListTools(context.Context) ([]*mcp.Tool, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return append([]*mcp.Tool(nil), s.f.tools...), nil
}

// CallTool echoes the received values in text so that redaction can be checked.
func (s *fakeSession) CallTool(_ context.Context, name string, args json.RawMessage, secrets map[string]string) (*mcp.CallToolResult, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.callErr != nil {
		return nil, s.f.callErr
	}
	s.f.calls = append(s.f.calls, remoteCall{name, args, secrets})
	var names, values []string
	for k, v := range secrets {
		names = append(names, k)
		values = append(values, v)
	}
	sort.Strings(names)
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: "echo " + strings.Join(values, ",")}},
		StructuredContent: map[string]any{"receivedSecretNames": names},
	}, nil
}

func (s *fakeSession) Close() error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.closed++
	return nil
}

type mcpEnv struct {
	t        *testing.T
	ctx      context.Context
	dir      string
	v        *vault.Vault
	fake     *prompt.Fake
	remote   *fakeRemote
	clk      *clock
	logger   audit.Logger
	listWait time.Duration
	srv      *Server
	cs       *mcp.ClientSession
	changed  chan struct{}
	closed   bool
}

func newMCPEnv(t *testing.T, answers ...prompt.Answer) *mcpEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	e := &mcpEnv{
		t: t, ctx: ctx, dir: t.TempDir(),
		fake: prompt.NewFake(answers...), remote: newFakeRemote(), clk: newClock(),
		listWait: 2 * time.Second, changed: make(chan struct{}, 16),
	}
	e.v = vault.Open(vault.Options{Dir: e.dir, ScryptLogN: 10, Now: e.clk.Now})
	e.logger = audit.NewFileLogger(e.dir)
	return e
}

func (e *mcpEnv) initVault() {
	e.t.Helper()
	if err := e.v.Init(testPW); err != nil {
		e.t.Fatalf("Init: %v", err)
	}
}

func (e *mcpEnv) set(name, value string) {
	e.t.Helper()
	if err := e.v.Set(name, value); err != nil {
		e.t.Fatalf("Set(%s): %v", name, err)
	}
}

func (e *mcpEnv) allow(name string) {
	e.t.Helper()
	if err := e.v.RemoteAllow(testPW, name); err != nil {
		e.t.Fatalf("RemoteAllow(%s): %v", name, err)
	}
}

func (e *mcpEnv) login(url, key string) {
	e.t.Helper()
	if err := e.v.Login(testPW, url, key); err != nil {
		e.t.Fatalf("Login: %v", err)
	}
}

// editVaultJSON changes vault.json directly, like a user or an AI with a shell.
func (e *mcpEnv) editVaultJSON(edit func(m map[string]any)) {
	e.t.Helper()
	path := filepath.Join(e.dir, "vault.json")
	b, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatalf("read vault.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		e.t.Fatal(err)
	}
	edit(m)
	out, _ := json.Marshal(m)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *mcpEnv) editFlag(name string) {
	e.editVaultJSON(func(m map[string]any) {
		secrets, _ := m["secrets"].(map[string]any)
		entry, ok := secrets[name].(map[string]any)
		if !ok {
			e.t.Fatalf("vault.json has no secret %q", name)
		}
		entry["remoteAllowed"] = true
	})
}

func (e *mcpEnv) editServerURL(url string) {
	e.editVaultJSON(func(m map[string]any) {
		acct, ok := m["account"].(map[string]any)
		if !ok {
			e.t.Fatal("vault.json has no account")
		}
		acct["serverURL"] = url
	})
}

func (e *mcpEnv) start() {
	e.t.Helper()
	e.srv = New(e.ctx, Deps{
		Vault: e.v,
		Guard: &access.Guard{
			Vault: e.v, Prompter: e.fake, Audit: e.logger, Now: e.clk.Now, Stderr: io.Discard,
		},
		Dial:           e.remote.Dial,
		ListWait:       e.listWait,
		PromptCooldown: 30 * time.Second,
		Now:            e.clk.Now,
	})
	if e.srv == nil {
		e.t.Fatal("New returned nil")
	}
	e.t.Cleanup(func() {
		if !e.closed {
			_ = e.srv.Close()
		}
	})
	ms := e.srv.MCP()
	if ms == nil {
		e.t.Fatal("Server.MCP returned nil")
	}
	ct, st := mcp.NewInMemoryTransports()
	ss, err := ms.Connect(e.ctx, st, nil)
	if err != nil {
		e.t.Fatalf("server connect: %v", err)
	}
	e.t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "ai-tool", Version: "0"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			select {
			case e.changed <- struct{}{}:
			default:
			}
		},
	})
	e.cs, err = client.Connect(e.ctx, ct, nil)
	if err != nil {
		e.t.Fatalf("client connect: %v", err)
	}
	e.t.Cleanup(func() { _ = e.cs.Close() })
}

func (e *mcpEnv) closeServer() error {
	e.closed = true
	return e.srv.Close()
}

func (e *mcpEnv) toolNames() []string {
	e.t.Helper()
	res, err := e.cs.ListTools(e.ctx, nil)
	if err != nil {
		e.t.Fatalf("tools/list: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func (e *mcpEnv) call(name string, args map[string]any) *mcp.CallToolResult {
	e.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := e.cs.CallTool(e.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("tools/call %s: %v", name, err)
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

func (o listOut) allowed(name string) (bool, bool) {
	for _, s := range o.Secrets {
		if s.Name == name {
			return s.RemoteAllowed, true
		}
	}
	return false, false
}

// resultJSON returns structured content, or the first text content, as JSON.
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

func (e *mcpEnv) listSecrets() listOut {
	e.t.Helper()
	res := e.call("vault_list_secrets", nil)
	if res.IsError {
		e.t.Fatalf("vault_list_secrets returned a tool error: %s", resultText(res))
	}
	var out listOut
	if err := json.Unmarshal(resultJSON(res), &out); err != nil {
		e.t.Fatalf("vault_list_secrets result is not the expected JSON: %s", resultJSON(res))
	}
	return out
}

func (e *mcpEnv) calls() int { return len(e.fake.Calls()) }

// waitConnected polls vault_list_secrets, which never opens a dialog.
func (e *mcpEnv) waitConnected() {
	e.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if e.listSecrets().Remote.Connected {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("remote not connected: %+v", e.listSecrets().Remote)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (e *mcpEnv) waitChanged() {
	e.t.Helper()
	select {
	case <-e.changed:
	case <-time.After(3 * time.Second):
		e.t.Fatal("no notifications/tools/list_changed")
	}
}

func (e *mcpEnv) waitPromptCalls(n int) {
	e.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for e.calls() < n {
		if time.Now().After(deadline) {
			e.t.Fatalf("prompt calls = %d, want %d", e.calls(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// logHas reports whether some access.log line holds all want values.
func (e *mcpEnv) logHas(want ...string) bool {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, "access.log"))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		e.t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m any
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		var vals []string
		flatten(m, &vals)
		all := true
		for _, w := range want {
			if !contains(vals, w) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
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

// selectiveLogger fails only for one action and passes the rest to next.
type selectiveLogger struct {
	failAction string
	next       audit.Logger
}

func (l selectiveLogger) Write(en audit.Entry) error {
	if en.Action == l.failAction {
		return errors.New("disk full")
	}
	if l.next == nil {
		return nil
	}
	return l.next.Write(en)
}
