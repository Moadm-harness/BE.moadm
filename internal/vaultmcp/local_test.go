package vaultmcp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/prompt"
)

var localTools = []string{"vault_get_secret", "vault_list_secrets"}

func TestAC10_ListSecrets_ShapeNoValueNoPrompt(t *testing.T) {
	e := newMCPEnv(t)
	e.initVault()
	e.set("KEY_A", "value-a-PLAIN-1")
	e.set("KEY_B", "value-b-PLAIN-2")
	e.allow("KEY_B")
	e.start()

	res := e.call("vault_list_secrets", nil)
	if strings.Contains(rawResult(res), "value-a-PLAIN-1") || strings.Contains(rawResult(res), "value-b-PLAIN-2") {
		t.Fatal("vault_list_secrets result contains a value")
	}
	out := e.listSecrets()
	if len(out.Secrets) != 2 {
		t.Fatalf("secrets = %+v, want 2", out.Secrets)
	}
	if a, ok := out.allowed("KEY_A"); !ok || a {
		t.Fatalf("KEY_A remoteAllowed = %v (present %v), want false", a, ok)
	}
	if b, ok := out.allowed("KEY_B"); !ok || !b {
		t.Fatalf("KEY_B remoteAllowed = %v (present %v), want true", b, ok)
	}
	if out.Remote.Reason == "" || out.Remote.Hint == "" {
		t.Fatalf("remote = %+v, want reason and hint", out.Remote)
	}
	if e.calls() != 0 {
		t.Fatalf("vault_list_secrets opened %d dialogs", e.calls())
	}
}

func TestAC10_ListSecrets_NeverPrompts_InEveryState(t *testing.T) {
	tests := []struct {
		name       string
		answers    []prompt.Answer
		setup      func(e *mcpEnv)
		listFirst  bool
		wantReason string
		connected  bool
	}{
		{name: "idle", setup: func(e *mcpEnv) { e.initVault(); e.login(testServer, testAcct) }, wantReason: "idle"},
		{name: "not_logged_in", setup: func(e *mcpEnv) { e.initVault() }, wantReason: "not_logged_in"},
		{
			name: "locked", answers: []prompt.Answer{{Err: prompt.ErrCanceled}},
			setup: func(e *mcpEnv) { e.initVault(); e.login(testServer, testAcct) }, listFirst: true, wantReason: "locked",
		},
		{
			name: "connected", answers: []prompt.Answer{{Password: testPW}},
			setup: func(e *mcpEnv) { e.initVault(); e.login(testServer, testAcct) }, listFirst: true, connected: true,
		},
		{
			name: "server_unreachable", answers: []prompt.Answer{{Password: testPW}},
			setup: func(e *mcpEnv) {
				e.initVault()
				e.login(testServer, testAcct)
				e.remote.set(func(f *fakeRemote) { f.dialErr = errors.New("connection refused") })
			},
			listFirst: true, wantReason: "server_unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newMCPEnv(t, tt.answers...)
			tt.setup(e)
			e.start()
			if tt.listFirst {
				e.toolNames()
			}
			before := e.calls()

			for range 2 {
				out := e.listSecrets()
				if tt.connected {
					if !out.Remote.Connected {
						t.Fatalf("remote = %+v, want connected", out.Remote)
					}
				} else if out.Remote.Connected || out.Remote.Reason != tt.wantReason || out.Remote.Hint == "" {
					t.Fatalf("remote = %+v, want reason %q with a hint", out.Remote, tt.wantReason)
				}
			}
			if e.calls() != before {
				t.Fatalf("vault_list_secrets opened a dialog: %d -> %d", before, e.calls())
			}
		})
	}
}

func TestEC11_ListSecrets_EditedFlagFalseAfterUnlock(t *testing.T) {
	e := newMCPEnv(t, prompt.Answer{Password: testPW})
	e.initVault()
	e.set("EDITED", "v1")
	e.set("REAL", "v2")
	e.allow("REAL")
	e.login(testServer, testAcct)
	e.editFlag("EDITED")
	e.start()

	e.toolNames()
	out := e.listSecrets()
	if a, ok := out.allowed("EDITED"); !ok || a {
		t.Fatalf("EDITED remoteAllowed = %v (present %v), want false after unlock", a, ok)
	}
	if a, _ := out.allowed("REAL"); !a {
		t.Fatal("REAL remoteAllowed = false, want true")
	}
}

func TestAC11_GetSecret_PromptsEveryCall(t *testing.T) {
	const value = "get-value-PLAIN-77"
	t.Run("two calls two dialogs", func(t *testing.T) {
		e := newMCPEnv(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
		e.initVault()
		e.set("KEY_A", value)
		e.start()

		for i := range 2 {
			res := e.call("vault_get_secret", map[string]any{"name": "KEY_A"})
			if res.IsError || !strings.Contains(rawResult(res), value) {
				t.Fatalf("call %d: IsError=%v result=%s", i+1, res.IsError, rawResult(res))
			}
		}
		calls := e.fake.Calls()
		if len(calls) != 2 {
			t.Fatalf("dialogs = %d, want 2", len(calls))
		}
		for _, c := range calls {
			if c.Action != "get" || c.Name != "KEY_A" || c.Channel != "mcp" {
				t.Fatalf("dialog request = %+v", c)
			}
		}
	})
	t.Run("unlocked remote does not skip the dialog", func(t *testing.T) {
		e := newMCPEnv(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
		e.initVault()
		e.set("KEY_A", value)
		e.allow("KEY_A")
		e.login(testServer, testAcct)
		e.start()

		e.toolNames()
		e.waitConnected()
		res := e.call("vault_get_secret", map[string]any{"name": "KEY_A"})
		if res.IsError || !strings.Contains(rawResult(res), value) {
			t.Fatalf("IsError=%v result=%s", res.IsError, rawResult(res))
		}
		if e.calls() != 2 {
			t.Fatalf("dialogs = %d, want 2 (unlock + get)", e.calls())
		}
	})
}

func TestEC02_BeforeInit_LocalToolsGuideInit(t *testing.T) {
	e := newMCPEnv(t, prompt.Answer{Password: testPW})
	e.start()

	if names := e.toolNames(); strings.Join(names, ",") != strings.Join(localTools, ",") {
		t.Fatalf("tools = %v, want %v", names, localTools)
	}
	out := e.listSecrets()
	if len(out.Secrets) != 0 || out.Remote.Reason != "not_initialized" || !strings.Contains(out.Remote.Hint, "moadm-vault init") {
		t.Fatalf("vault_list_secrets = %+v", out)
	}
	res := e.call("vault_get_secret", map[string]any{"name": "KEY_A"})
	if !res.IsError || !strings.Contains(resultText(res), "moadm-vault init") {
		t.Fatalf("vault_get_secret = IsError %v, %q", res.IsError, resultText(res))
	}
	if e.calls() != 0 || len(e.remote.dialList()) != 0 {
		t.Fatalf("dialogs = %d, dials = %d; want 0, 0", e.calls(), len(e.remote.dialList()))
	}

	// Why: no cooldown for not_initialized, so the next tools/list after init and login connects.
	e.initVault()
	e.login(testServer, testAcct)
	if names := e.toolNames(); !contains(names, "vault_check") {
		t.Fatalf("tools after init+login = %v, want vault_check", names)
	}
}

func TestEC07_ConnectWrongPassword_LockedAndLogged(t *testing.T) {
	e := newMCPEnv(t, prompt.Answer{Password: "wrong-password-0"})
	e.initVault()
	e.login(testServer, testAcct)
	e.start()

	if names := e.toolNames(); contains(names, "vault_check") {
		t.Fatalf("tools = %v, remote tool listed with a wrong password", names)
	}
	if out := e.listSecrets(); out.Remote.Reason != "locked" {
		t.Fatalf("remote = %+v, want locked", out.Remote)
	}
	if n := len(e.remote.dialList()); n != 0 {
		t.Fatalf("dialed %d times with a wrong password", n)
	}
	if !e.logHas("unlock", "mcp", "denied:wrong_password") {
		t.Fatal("access.log has no unlock denied:wrong_password line")
	}
}

func TestEC07_GetSecretWrongPassword_ToolErrorNoValue(t *testing.T) {
	const value = "get-value-PLAIN-78"
	e := newMCPEnv(t, prompt.Answer{Password: "wrong-password-0"})
	e.initVault()
	e.set("KEY_A", value)
	e.start()

	res := e.call("vault_get_secret", map[string]any{"name": "KEY_A"})
	if !res.IsError || strings.Contains(rawResult(res), value) {
		t.Fatalf("IsError=%v result=%s", res.IsError, rawResult(res))
	}
	if !e.logHas("get", "KEY_A", "mcp", "denied:wrong_password") {
		t.Fatal("access.log has no get denied:wrong_password line")
	}
}

func TestEC06_GetSecretMissingName_ToolErrorNoPrompt(t *testing.T) {
	e := newMCPEnv(t, prompt.Answer{Password: testPW})
	e.initVault()
	e.start()

	if res := e.call("vault_get_secret", map[string]any{"name": "MISSING"}); !res.IsError {
		t.Fatal("vault_get_secret for a missing name is not a tool error")
	}
	if e.calls() != 0 {
		t.Fatalf("dialogs = %d, want 0", e.calls())
	}
}

func TestEC08_ConnectCanceled_LockedWithCooldown(t *testing.T) {
	for _, cause := range []error{prompt.ErrCanceled, prompt.ErrTimeout} {
		t.Run(cause.Error(), func(t *testing.T) {
			e := newMCPEnv(t, prompt.Answer{Err: cause}, prompt.Answer{Password: testPW})
			e.initVault()
			e.login(testServer, testAcct)
			e.start()

			if names := e.toolNames(); contains(names, "vault_check") {
				t.Fatalf("tools = %v after a canceled dialog", names)
			}
			if out := e.listSecrets(); out.Remote.Reason != "locked" || out.Remote.Hint == "" {
				t.Fatalf("remote = %+v, want locked with a hint", out.Remote)
			}
			e.clk.Advance(10 * time.Second)
			e.toolNames()
			if e.calls() != 1 {
				t.Fatalf("dialog reopened in the cooldown: %d dialogs", e.calls())
			}
			e.clk.Advance(21 * time.Second)
			if names := e.toolNames(); !contains(names, "vault_check") {
				t.Fatalf("tools after the cooldown = %v, want vault_check", names)
			}
			if e.calls() != 2 {
				t.Fatalf("dialogs = %d, want 2", e.calls())
			}
		})
	}
	t.Run("relogin skips the cooldown", func(t *testing.T) {
		e := newMCPEnv(t, prompt.Answer{Err: prompt.ErrCanceled}, prompt.Answer{Password: testPW})
		e.initVault()
		e.login(testServer, testAcct)
		e.start()

		e.toolNames()
		e.login(newServer, newAcct)
		if names := e.toolNames(); !contains(names, "vault_check") {
			t.Fatalf("tools after re-login = %v, want vault_check", names)
		}
		dials := e.remote.dialList()
		if len(dials) == 0 || dials[len(dials)-1] != (dialCall{newServer, newAcct}) {
			t.Fatalf("dials = %+v, want the new address and key", dials)
		}
	})
}
