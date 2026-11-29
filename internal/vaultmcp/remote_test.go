package vaultmcp

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/prompt"
)

// readyRemote prepares an initialized, logged-in vault with an allowed diag secret.
func readyRemote(t *testing.T, answers ...prompt.Answer) *mcpEnv {
	t.Helper()
	e := newMCPEnv(t, answers...)
	e.initVault()
	e.set(diagSecret, diagValue)
	e.allow(diagSecret)
	e.login(testServer, testAcct)
	return e
}

func TestAC12_ToolsList_IncludesRemoteTools(t *testing.T) {
	t.Run("connect within ListWait", func(t *testing.T) {
		e := readyRemote(t, prompt.Answer{Password: testPW})
		e.start()

		names := e.toolNames()
		for _, want := range append(localTools, "vault_check") {
			if !contains(names, want) {
				t.Fatalf("tools = %v, want %s", names, want)
			}
		}
		calls := e.fake.Calls()
		if len(calls) != 1 || calls[0].Host != testServer || calls[0].Channel != "mcp" {
			t.Fatalf("dialogs = %+v; want one that shows %s", calls, testServer)
		}
		if d := e.remote.dialList(); len(d) != 1 || d[0] != (dialCall{testServer, testAcct}) {
			t.Fatalf("dials = %+v", d)
		}
	})
	t.Run("slow dialog returns local tools then list_changed", func(t *testing.T) {
		release := make(chan struct{})
		e := readyRemote(t, prompt.Answer{Password: testPW, Block: release})
		e.listWait = 150 * time.Millisecond
		e.start()

		start := time.Now()
		names := e.toolNames()
		if time.Since(start) > 2*time.Second {
			t.Fatalf("tools/list waited %v while the dialog was open", time.Since(start))
		}
		if strings.Join(names, ",") != strings.Join(localTools, ",") {
			t.Fatalf("first tools/list = %v, want only local tools", names)
		}
		close(release)
		e.waitChanged()
		if names := e.toolNames(); !contains(names, "vault_check") {
			t.Fatalf("tools after list_changed = %v", names)
		}
		if e.calls() != 1 {
			t.Fatalf("dialogs = %d, want 1", e.calls())
		}
	})
}

func TestAC12_ConcurrentToolsList_OneDialog(t *testing.T) {
	release := make(chan struct{})
	e := readyRemote(t, prompt.Answer{Password: testPW, Block: release})
	e.listWait = 100 * time.Millisecond
	e.start()

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.cs.ListTools(e.ctx, nil); err != nil {
				t.Errorf("tools/list: %v", err)
			}
		}()
	}
	wg.Wait()
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1 for two tools/list", e.calls())
	}
	close(release)
	e.waitConnected()
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d after connect, want 1", e.calls())
	}
}

func TestAC12_InvalidRemoteToolsSkipped(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	e.remote.set(func(f *fakeRemote) {
		f.tools = []*mcp.Tool{
			checkTool("vault_check", diagSecret),
			{Name: "no_meta_ok", InputSchema: map[string]any{"type": "object"}},
			{Name: "bad_schema", InputSchema: map[string]any{"type": "string"}},
			{Name: "bad_meta_type", InputSchema: map[string]any{"type": "object"}, Meta: mcp.Meta{"moadm/requiredSecrets": diagSecret}},
			checkTool("bad_meta_name", "1bad-name"),
			{Name: "vault_get_secret", InputSchema: map[string]any{"type": "object"}},
		}
	})
	e.start()

	names := e.toolNames()
	for _, want := range []string{"vault_check", "no_meta_ok"} {
		if !contains(names, want) {
			t.Fatalf("tools = %v, want %s", names, want)
		}
	}
	for _, bad := range []string{"bad_schema", "bad_meta_type", "bad_meta_name"} {
		if contains(names, bad) {
			t.Fatalf("tools = %v, invalid tool %s listed", names, bad)
		}
	}
	n := 0
	for _, name := range names {
		if name == "vault_get_secret" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("vault_get_secret listed %d times", n)
	}
	res := e.call("vault_get_secret", map[string]any{"name": diagSecret})
	if res.IsError || !strings.Contains(rawResult(res), diagValue) || len(e.remote.callList()) != 0 {
		t.Fatalf("vault_get_secret was not the local tool: %s", rawResult(res))
	}
}

func TestAC13_RemoteCall_DialogAtListThenNone_ValueRedacted(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW})
	e.start()
	e.toolNames()
	if e.calls() != 1 {
		t.Fatalf("dialogs after tools/list = %d, want 1", e.calls())
	}

	for i := range 2 {
		res, err := e.cs.CallTool(e.ctx, &mcp.CallToolParams{
			Name:      "vault_check",
			Arguments: map[string]any{"x": 1},
			Meta:      mcp.Meta{"moadm/secrets": map[string]any{diagSecret: "ai-injected"}},
		})
		if err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
		if res.IsError {
			t.Fatalf("call %d: tool error %s", i+1, resultText(res))
		}
		if strings.Contains(rawResult(res), diagValue) {
			t.Fatalf("call %d: result contains the secret value: %s", i+1, rawResult(res))
		}
		if !strings.Contains(rawResult(res), diagSecret) {
			t.Fatalf("call %d: result has no secret name: %s", i+1, rawResult(res))
		}
	}
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1 (none on vault_check)", e.calls())
	}
	calls := e.remote.callList()
	if len(calls) != 2 {
		t.Fatalf("remote calls = %d, want 2", len(calls))
	}
	for _, c := range calls {
		if len(c.secrets) != 1 || c.secrets[diagSecret] != diagValue {
			t.Fatalf("sent secret names %v; want only the stored %s", keys(c.secrets), diagSecret)
		}
		var args map[string]any
		if err := json.Unmarshal(c.args, &args); err != nil || args["x"] != float64(1) {
			t.Fatalf("sent arguments = %s", c.args)
		}
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestAC13_NewlyAllowedKey_ConcurrentCalls_OneExtraDialog(t *testing.T) {
	release := make(chan struct{})
	e := readyRemote(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW, Block: release})
	e.set("K2", "k2-value-SECRET")
	e.remote.set(func(f *fakeRemote) { f.tools = []*mcp.Tool{checkTool("need_k2", "K2")} })
	e.start()
	e.toolNames()
	e.allow("K2")

	results := make(chan *mcp.CallToolResult, 2)
	for range 2 {
		go func() {
			res, err := e.cs.CallTool(e.ctx, &mcp.CallToolParams{Name: "need_k2", Arguments: map[string]any{}})
			if err != nil {
				t.Errorf("tools/call: %v", err)
				res = &mcp.CallToolResult{IsError: true}
			}
			results <- res
		}()
	}
	e.waitPromptCalls(2)
	time.Sleep(100 * time.Millisecond)
	if e.calls() != 2 {
		t.Fatalf("dialogs = %d, want 2 (unlock + one extra)", e.calls())
	}
	close(release)
	for range 2 {
		if res := <-results; res.IsError {
			t.Fatalf("tool error: %s", resultText(res))
		}
	}
	for _, c := range e.remote.callList() {
		if c.secrets["K2"] != "k2-value-SECRET" {
			t.Fatal("K2 was not sent after the extra dialog")
		}
	}
}

func TestEC14_DenyDuringExtraDialog_NotSent(t *testing.T) {
	release := make(chan struct{})
	e := readyRemote(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW, Block: release})
	e.set("K2", "k2-value-SECRET")
	e.remote.set(func(f *fakeRemote) { f.tools = []*mcp.Tool{checkTool("need_k2", "K2")} })
	e.start()
	e.toolNames()
	e.allow("K2")

	done := make(chan *mcp.CallToolResult, 1)
	go func() {
		res, err := e.cs.CallTool(e.ctx, &mcp.CallToolParams{Name: "need_k2", Arguments: map[string]any{}})
		if err != nil {
			t.Errorf("tools/call: %v", err)
			res = &mcp.CallToolResult{}
		}
		done <- res
	}()
	e.waitPromptCalls(2)
	if err := e.v.RemoteDeny("K2"); err != nil {
		t.Fatalf("RemoteDeny: %v", err)
	}
	close(release)
	res := <-done
	if !res.IsError || !strings.Contains(resultText(res), "moadm-vault remote allow K2") {
		t.Fatalf("IsError=%v text=%q", res.IsError, resultText(res))
	}
	if n := len(e.remote.callList()); n != 0 {
		t.Fatalf("sent %d calls after deny", n)
	}
}

func TestAC15_RemoteSendLogFails_NotSent(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW})
	e.logger = selectiveLogger{failAction: "remote_send", next: e.logger}
	e.start()
	e.toolNames()

	if res := e.call("vault_check", nil); !res.IsError {
		t.Fatal("vault_check succeeded although remote_send could not be logged")
	}
	if n := len(e.remote.callList()); n != 0 {
		t.Fatalf("sent %d calls without an access record", n)
	}
}

func TestEC15_NotLoggedIn_NoRemoteToolsNoDialog(t *testing.T) {
	e := newMCPEnv(t, prompt.Answer{Password: testPW})
	e.initVault()
	e.start()

	if names := e.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v, want only local tools", names)
	}
	out := e.listSecrets()
	if out.Remote.Connected || out.Remote.Reason != "not_logged_in" || !strings.Contains(out.Remote.Hint, "moadm-vault login") {
		t.Fatalf("remote = %+v", out.Remote)
	}
	if e.calls() != 0 || len(e.remote.dialList()) != 0 {
		t.Fatalf("dialogs = %d, dials = %d; want 0, 0", e.calls(), len(e.remote.dialList()))
	}

	e.login(testServer, testAcct)
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after login = %v, want vault_check without a cooldown", names)
	}
}

func TestEC16_InsecureStoredURL_NoDialogNoDial(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW})
	e.editServerURL("http://example.com")
	e.start()

	if names := e.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v with an insecure address", names)
	}
	out := e.listSecrets()
	if out.Remote.Reason != "insecure_url" || !strings.Contains(out.Remote.Hint, "moadm-vault login") {
		t.Fatalf("remote = %+v", out.Remote)
	}
	if e.calls() != 0 || len(e.remote.dialList()) != 0 {
		t.Fatalf("dialogs = %d, dials = %d; want 0, 0", e.calls(), len(e.remote.dialList()))
	}
}

func TestEC17_AccountTampered_NoDialogUntilRelogin(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	e.editServerURL("https://evil.example.com")
	e.start()

	e.toolNames()
	out := e.listSecrets()
	if out.Remote.Reason != "account_tampered" || !strings.Contains(out.Remote.Hint, "moadm-vault login") {
		t.Fatalf("remote = %+v", out.Remote)
	}
	if !e.logHas("unlock", "mcp", "error:account_tampered") {
		t.Fatal("access.log has no unlock error:account_tampered line")
	}
	e.clk.Advance(5 * time.Minute)
	e.toolNames()
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d before re-login, want 1", e.calls())
	}

	e.login(testServer, testAcct)
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after re-login = %v", names)
	}
	for _, d := range e.remote.dialList() {
		if d.url != testServer {
			t.Fatalf("dialed %s", d.url)
		}
	}
}

func TestEC17_UnreachableAfterUnlock_ReconnectWithoutDialog(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW})
	e.remote.set(func(f *fakeRemote) { f.dialErr = errors.New("connection refused") })
	e.start()

	if names := e.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v, want only local tools", names)
	}
	out := e.listSecrets()
	if out.Remote.Connected || out.Remote.Reason != "server_unreachable" || out.Remote.Hint == "" {
		t.Fatalf("remote = %+v", out.Remote)
	}

	e.remote.set(func(f *fakeRemote) { f.dialErr = nil })
	e.listSecrets()
	e.waitConnected()
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after reconnect = %v", names)
	}
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1 (reconnect keeps the unlocked material)", e.calls())
	}
	if n := len(e.remote.dialList()); n < 2 {
		t.Fatalf("dials = %d, want a reconnect", n)
	}
}

func TestEC17_CallTransportFailure_RemovesRemoteTools(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW})
	e.start()
	e.toolNames()

	e.remote.set(func(f *fakeRemote) {
		f.callErr = errors.New("broken pipe")
		f.dialErr = errors.New("connection refused")
	})
	if res := e.call("vault_check", nil); !res.IsError {
		t.Fatal("transport failure is not a tool error")
	}
	if out := e.listSecrets(); out.Remote.Reason != "server_unreachable" {
		t.Fatalf("remote = %+v, want server_unreachable", out.Remote)
	}
	if names := e.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v, remote tool still listed", names)
	}

	e.remote.set(func(f *fakeRemote) { f.callErr, f.dialErr = nil, nil })
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after the server returns = %v", names)
	}
	if e.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1", e.calls())
	}
}

func TestAC12_ReloginWhileConnected_UsesNewAddress(t *testing.T) {
	e := readyRemote(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	e.start()
	e.toolNames()
	e.waitConnected()

	e.login(newServer, newAcct)
	if res := e.call("vault_check", nil); !res.IsError {
		t.Fatal("vault_check with stale unlocked material is not a tool error")
	}
	if n := len(e.remote.callList()); n != 0 {
		t.Fatalf("sent %d calls with stale material", n)
	}
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after re-login = %v", names)
	}
	if e.calls() != 2 {
		t.Fatalf("dialogs = %d, want 2", e.calls())
	}
	d := e.remote.dialList()
	if len(d) == 0 || d[len(d)-1] != (dialCall{newServer, newAcct}) {
		t.Fatalf("dials = %+v, want the new address last", d)
	}
}

func TestAC12_Close_StopsBackgroundConnect(t *testing.T) {
	t.Run("blocked dial", func(t *testing.T) {
		e := readyRemote(t, prompt.Answer{Password: testPW})
		e.remote.set(func(f *fakeRemote) { f.dialBlock = make(chan struct{}) })
		e.listWait = 50 * time.Millisecond
		e.start()
		e.toolNames()
		deadline := time.Now().Add(3 * time.Second)
		for len(e.remote.dialList()) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no dial started")
			}
			time.Sleep(5 * time.Millisecond)
		}

		closed := make(chan error, 1)
		go func() { closed <- e.closeServer() }()
		select {
		case err := <-closed:
			if err != nil {
				t.Fatalf("Close: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Close did not return")
		}
		select {
		case <-e.remote.dialAborted:
		case <-time.After(time.Second):
			t.Fatal("background dial still running after Close")
		}
	})
	t.Run("connected session", func(t *testing.T) {
		e := readyRemote(t, prompt.Answer{Password: testPW})
		e.start()
		e.toolNames()
		e.waitConnected()

		if err := e.closeServer(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		e.remote.mu.Lock()
		defer e.remote.mu.Unlock()
		if e.remote.closed != 1 {
			t.Fatalf("remote session closed %d times, want 1", e.remote.closed)
		}
	})
}
