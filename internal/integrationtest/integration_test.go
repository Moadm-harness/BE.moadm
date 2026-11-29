package integrationtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/prompt"
)

func TestAC09_BearerHeaderArrives(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()

	if names := s.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools = %v", names)
	}
	auths := s.rec.authHeaders()
	if len(auths) == 0 {
		t.Fatal("server got no request")
	}
	for _, a := range auths {
		if a != "Bearer "+acctToken {
			t.Fatalf("Authorization = %q, want the stored account key", a)
		}
	}
}

func TestAC10_ListSecretsShape(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.ready()
	s.set("LOCAL_ONLY", "local-only-PLAIN-1")
	s.startMCP()
	s.toolNames()

	res := s.call("vault_list_secrets", nil)
	if strings.Contains(rawResult(res), diagValue) || strings.Contains(rawResult(res), "local-only-PLAIN-1") {
		t.Fatal("vault_list_secrets result contains a value")
	}
	out := s.listSecrets()
	if !out.Remote.Connected {
		t.Fatalf("remote = %+v, want connected", out.Remote)
	}
	got := map[string]bool{}
	for _, sec := range out.Secrets {
		got[sec.Name] = sec.RemoteAllowed
	}
	if len(got) != 2 || !got[diagSecret] || got["LOCAL_ONLY"] {
		t.Fatalf("secrets = %+v", out.Secrets)
	}
	if s.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1 (tools/list only)", s.calls())
	}
}

func TestAC11_GetSecretPromptsEveryCall(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	s.initVault()
	s.set("KEY_A", "value-a-PLAIN-integration")
	s.startMCP()

	for i := range 2 {
		res := s.call("vault_get_secret", map[string]any{"name": "KEY_A"})
		if res.IsError || !strings.Contains(rawResult(res), "value-a-PLAIN-integration") {
			t.Fatalf("call %d: IsError=%v %s", i+1, res.IsError, rawResult(res))
		}
	}
	if s.calls() != 2 {
		t.Fatalf("dialogs = %d, want 2", s.calls())
	}
}

func TestAC12_RemoteToolsListed(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()

	names := s.toolNames()
	for _, want := range append(localTools, "vault_check") {
		if !contains(names, want) {
			t.Fatalf("tools = %v, want %s", names, want)
		}
	}
}

func TestAC13_OnePromptThenNone(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()
	s.toolNames()

	for i := range 2 {
		res := s.call("vault_check", nil)
		if res.IsError {
			t.Fatalf("call %d: tool error %s", i+1, resultText(res))
		}
		var out struct {
			ReceivedSecretNames []string `json:"receivedSecretNames"`
		}
		if err := json.Unmarshal(resultJSON(res), &out); err != nil || len(out.ReceivedSecretNames) != 1 || out.ReceivedSecretNames[0] != diagSecret {
			t.Fatalf("call %d: result = %s", i+1, resultJSON(res))
		}
		if strings.Contains(rawResult(res), diagValue) {
			t.Fatalf("call %d: result contains the value", i+1)
		}
	}
	if s.calls() != 1 {
		t.Fatalf("dialogs = %d, want 1", s.calls())
	}
}

func TestAC15_MCPLogLines(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()
	s.toolNames()
	s.call("vault_get_secret", map[string]any{"name": diagSecret})
	s.call("vault_check", nil)

	count := map[string]int{}
	for _, l := range s.logLines() {
		for _, action := range []string{"unlock", "get", "remote_send"} {
			if contains(l, action) {
				count[action]++
				if !hasAll(l, "mcp", "ok") {
					t.Errorf("%s line = %v, want channel mcp and result ok", action, l)
				}
				if action != "unlock" && !contains(l, diagSecret) {
					t.Errorf("%s line = %v, want the key name", action, l)
				}
			}
		}
		if contains(l, diagValue) || contains(l, testPW) || contains(l, acctToken) {
			t.Fatalf("access.log line has a secret: %v", l)
		}
	}
	for _, action := range []string{"unlock", "get", "remote_send"} {
		if count[action] != 1 {
			t.Errorf("%s lines = %d, want 1", action, count[action])
		}
	}
}

func TestEC02_MCPBeforeInit(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.startMCP()

	if names := s.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v", names)
	}
	out := s.listSecrets()
	if len(out.Secrets) != 0 || out.Remote.Reason != "not_initialized" || !strings.Contains(out.Remote.Hint, "moadm-vault init") {
		t.Fatalf("vault_list_secrets = %+v", out)
	}
	res := s.call("vault_get_secret", map[string]any{"name": "ANY"})
	if !res.IsError || !strings.Contains(resultText(res), "moadm-vault init") {
		t.Fatalf("vault_get_secret = IsError %v, %q", res.IsError, resultText(res))
	}
	if s.calls() != 0 || s.rec.count("") != 0 {
		t.Fatalf("dialogs = %d, server requests = %d; want 0, 0", s.calls(), s.rec.count(""))
	}
}

func TestEC07_MCPWrongPasswordToolError(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: "wrong-password-0"})
	s.initVault()
	s.set("KEY_A", "value-a-PLAIN-wrong")
	s.startMCP()

	res := s.call("vault_get_secret", map[string]any{"name": "KEY_A"})
	if !res.IsError || strings.Contains(rawResult(res), "value-a-PLAIN-wrong") {
		t.Fatalf("IsError=%v %s", res.IsError, rawResult(res))
	}
	if !s.logHas("get", "KEY_A", "mcp", "denied:wrong_password") {
		t.Fatalf("access.log = %v", s.logLines())
	}
}

func TestEC08_ConnectCancelLocked(t *testing.T) {
	s := newStack(t, prompt.Answer{Err: prompt.ErrCanceled})
	s.ready()
	s.startMCP()

	if names := s.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v after cancel", names)
	}
	out := s.listSecrets()
	if out.Remote.Connected || out.Remote.Reason != "locked" || out.Remote.Hint == "" {
		t.Fatalf("remote = %+v", out.Remote)
	}
	if s.rec.count("") != 0 {
		t.Fatalf("server got %d requests after cancel", s.rec.count(""))
	}
	if !s.logHas("unlock", "mcp", "denied:canceled") {
		t.Fatalf("access.log = %v", s.logLines())
	}
}

func TestEC13_MissingSecret(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.initVault()
	s.login(s.ts.URL)
	s.startMCP()
	s.toolNames()

	res := s.call("vault_check", nil)
	if !res.IsError || !strings.Contains(resultText(res), "moadm-vault set "+diagSecret) {
		t.Fatalf("IsError=%v %q", res.IsError, resultText(res))
	}
	if n := s.rec.count("tools/call"); n != 0 {
		t.Fatalf("server got %d tools/call", n)
	}
}

func TestEC14_NotAllowed(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.initVault()
	s.set(diagSecret, diagValue)
	s.login(s.ts.URL)
	s.startMCP()
	s.toolNames()

	res := s.call("vault_check", nil)
	if !res.IsError || !strings.Contains(resultText(res), "moadm-vault remote allow "+diagSecret) {
		t.Fatalf("IsError=%v %q", res.IsError, resultText(res))
	}
	if n := s.rec.count("tools/call"); n != 0 {
		t.Fatalf("server got %d tools/call", n)
	}
}

func TestEC14_AfterUnlock_DenyUpdateDeleteReflected(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()
	s.toolNames()

	t.Run("EC-14 deny", func(t *testing.T) {
		if err := s.v.RemoteDeny(diagSecret); err != nil {
			t.Fatalf("RemoteDeny: %v", err)
		}
		res := s.call("test_capture", nil)
		if !res.IsError || !strings.Contains(resultText(res), "moadm-vault remote allow "+diagSecret) {
			t.Fatalf("IsError=%v %q", res.IsError, resultText(res))
		}
		if n := s.rec.count("tools/call"); n != 0 {
			t.Fatalf("server got %d tools/call after deny", n)
		}
		s.allow(diagSecret)
	})
	t.Run("AC-05 update sends the new value", func(t *testing.T) {
		if _, err := s.v.Update(testPW, diagSecret, "updated-VALUE-2"); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if res := s.call("test_capture", nil); res.IsError {
			t.Fatalf("tool error %q", resultText(res))
		}
		if got := s.capt.last(); got != "updated-VALUE-2" {
			t.Fatalf("server got a value of %d bytes, want the updated value", len(got))
		}
	})
	t.Run("EC-13 delete", func(t *testing.T) {
		if err := s.v.Delete(testPW, diagSecret); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		before := s.rec.count("tools/call")
		res := s.call("test_capture", nil)
		if !res.IsError || !strings.Contains(resultText(res), "moadm-vault set "+diagSecret) {
			t.Fatalf("IsError=%v %q", res.IsError, resultText(res))
		}
		if s.rec.count("tools/call") != before {
			t.Fatal("server got a tools/call after delete")
		}
	})
}

func TestEC15_NotLoggedIn(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.initVault()
	s.startMCP()

	if names := s.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v", names)
	}
	out := s.listSecrets()
	if out.Remote.Connected || out.Remote.Reason != "not_logged_in" || !strings.Contains(out.Remote.Hint, "moadm-vault login") {
		t.Fatalf("remote = %+v", out.Remote)
	}
	if s.calls() != 0 || s.rec.count("") != 0 {
		t.Fatalf("dialogs = %d, requests = %d; want 0, 0", s.calls(), s.rec.count(""))
	}
}

func TestEC16_InsecureURL(t *testing.T) {
	s := newStack(t, prompt.Answer{Password: testPW})
	s.initVault()
	if err := s.v.Login(testPW, "http://moadm.example.com", acctToken); err == nil {
		t.Fatal("Login accepted plain http to a non-loopback host")
	}
	s.startMCP()

	if names := s.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v", names)
	}
	if s.calls() != 0 || s.rec.count("") != 0 {
		t.Fatalf("dialogs = %d, requests = %d; want 0, 0", s.calls(), s.rec.count(""))
	}
}

func TestEC16_RedirectNotFollowed(t *testing.T) {
	other := &recorder{}
	target := httptest.NewServer(other.wrap(http.NotFoundHandler()))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/vault/mcp", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	s := newStack(t, prompt.Answer{Password: testPW})
	s.initVault()
	s.set(diagSecret, diagValue)
	s.allow(diagSecret)
	s.login(redirect.URL)
	s.startMCP()

	if names := s.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v through a redirect", names)
	}
	if n := other.count(""); n != 0 {
		t.Fatalf("redirect target got %d requests (auth %v)", n, other.authHeaders())
	}
}

func TestEC17_ServerUnreachable(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()

	s := newStack(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	s.initVault()
	s.set("KEY_A", "value-a-PLAIN-unreach")
	s.login(goneURL)
	s.startMCP()

	if names := s.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v", names)
	}
	out := s.listSecrets()
	if out.Remote.Connected || out.Remote.Reason != "server_unreachable" || out.Remote.Hint == "" {
		t.Fatalf("remote = %+v", out.Remote)
	}
	res := s.call("vault_get_secret", map[string]any{"name": "KEY_A"})
	if res.IsError || !strings.Contains(rawResult(res), "value-a-PLAIN-unreach") {
		t.Fatalf("local tool failed while the server is down: %s", rawResult(res))
	}
}

// Spec fix "Assumption (server address)": only the address stored by login is used.
func TestAssumptionServerURL_EnvVarIgnored(t *testing.T) {
	other := &recorder{}
	decoy := httptest.NewServer(other.wrap(http.NotFoundHandler()))
	defer decoy.Close()
	t.Setenv("MOADM_SERVER_URL", decoy.URL)

	s := newStack(t, prompt.Answer{Password: testPW})
	s.ready()
	s.startMCP()

	if names := s.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools = %v", names)
	}
	if n := other.count(""); n != 0 {
		t.Fatalf("decoy server from the environment got %d requests", n)
	}
}

// Plan dependency rule: the store never imports the dialog, the log or MCP; the server never imports the store.
func TestImportRules(t *testing.T) {
	const mod = "github.com/Moadm-harness/BE.moadm"
	rules := map[string][]string{
		mod + "/internal/vault":       {mod + "/internal/prompt", mod + "/internal/audit", "github.com/modelcontextprotocol/go-sdk"},
		mod + "/internal/access":      {"github.com/modelcontextprotocol/go-sdk"},
		mod + "/internal/rest/mcpapi": {mod + "/internal/vault"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var mu sync.Mutex
	var wg sync.WaitGroup
	for pkg, forbidden := range rules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := exec.CommandContext(ctx, "go", "list", "-deps", pkg).Output()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("go list -deps %s: %v", pkg, err)
				return
			}
			for _, dep := range strings.Fields(string(out)) {
				for _, f := range forbidden {
					if dep == f || strings.HasPrefix(dep, f+"/") {
						t.Errorf("%s imports %s", pkg, dep)
					}
				}
			}
		}()
	}
	wg.Wait()
}
