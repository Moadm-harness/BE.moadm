package cli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/cli"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

func TestAC01_Init_TwoMatchingPasswords(t *testing.T) {
	t.Run("match", func(t *testing.T) {
		e := newCLI(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
		e.mustExit(0, "init")
		if e.calls() != 2 {
			t.Fatalf("init prompted %d times, want 2", e.calls())
		}
		if _, err := os.Stat(filepath.Join(e.dir, "vault.json")); err != nil {
			t.Fatalf("vault.json not created: %v", err)
		}
		e.mustExit(0, "list")
		if list, err := e.v.List(); err != nil || len(list) != 0 {
			t.Fatalf("List = %v, %v; want 0 entries", list, err)
		}
	})
	t.Run("mismatch creates no file", func(t *testing.T) {
		e := newCLI(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: "different-pw-2"})
		e.mustExit(1, "init")
		if _, err := os.Stat(filepath.Join(e.dir, "vault.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("vault.json exists after a mismatch: %v", err)
		}
	})
}

func TestAC02_Set_NoPromptNotRemoteAllowed(t *testing.T) {
	const value = "set-value-PLAIN-123"
	e := newInitCLI(t)
	e.inputs = []string{value}

	e.mustExit(0, "set", "API_KEY")
	if e.calls() != 0 {
		t.Fatalf("set prompted %d times, want 0", e.calls())
	}
	info, ok := e.info("API_KEY")
	if !ok || info.RemoteAllowed {
		t.Fatalf("List entry = %+v, %v; want present and not remote-allowed", info, ok)
	}
	if bytes.Contains(e.vaultBytes(), []byte(value)) {
		t.Fatal("vault.json contains the plaintext value")
	}
}

func TestAC03_List_ShowsNameFlagTime_NoValue(t *testing.T) {
	e := newInitCLI(t)
	e.seed("KEY_A", "value-of-a-111")
	e.seed("KEY_B", "value-of-b-222")
	if err := e.v.RemoteAllow(testPW, "KEY_B"); err != nil {
		t.Fatalf("RemoteAllow: %v", err)
	}

	e.mustExit(0, "list")
	out := e.stdout.String()
	if e.calls() != 0 {
		t.Fatalf("list prompted %d times", e.calls())
	}
	if strings.Contains(out, "value-of-a-111") || strings.Contains(out, "value-of-b-222") {
		t.Fatal("list output contains a value")
	}
	if !strings.Contains(out, "2026-11-29") {
		t.Fatalf("list output has no time: %q", out)
	}
	lineOf := func(name string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, name) {
				return l
			}
		}
		t.Fatalf("list output has no %s: %q", name, out)
		return ""
	}
	// Why: both rows share the same times, so only the remote-allow column can make them differ.
	a := strings.ReplaceAll(lineOf("KEY_A"), "KEY_A", "KEY")
	b := strings.ReplaceAll(lineOf("KEY_B"), "KEY_B", "KEY")
	if a == b {
		t.Fatalf("list does not show the remote-allow difference: %q vs %q", a, b)
	}
}

func TestAC04_Get_PrintsValueExactly(t *testing.T) {
	const value = "exact value\twith tab"
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", value)

	e.mustExit(0, "get", "NAME")
	if got := e.stdout.String(); got != value {
		t.Fatalf("stdout = %q, want %q", got, value)
	}
	calls := e.fake.Calls()
	if len(calls) != 1 || calls[0].Action != "get" || calls[0].Name != "NAME" || calls[0].Channel != "cli" {
		t.Fatalf("prompt calls = %+v", calls)
	}
}

func TestAC05_Update_NewValueKeepsRemoteAllow(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", "old")
	if err := e.v.RemoteAllow(testPW, "NAME"); err != nil {
		t.Fatalf("RemoteAllow: %v", err)
	}
	e.inputs = []string{"new"}

	e.mustExit(0, "update", "NAME")
	if got, err := e.v.Get(testPW, "NAME"); err != nil || got != "new" {
		t.Fatalf("Get = %q, %v; want new", got, err)
	}
	if info, _ := e.info("NAME"); !info.RemoteAllowed {
		t.Fatal("update turned remote allow off")
	}
}

func TestAC06_Delete_RemovesName(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", "v")
	e.seed("KEEP", "k")
	if _, ok := e.info("NAME"); !ok {
		t.Fatal("precondition: list has no NAME")
	}

	e.mustExit(0, "delete", "NAME")
	if _, ok := e.info("NAME"); ok {
		t.Fatal("list still has NAME")
	}
	if _, ok := e.info("KEEP"); !ok {
		t.Fatal("delete removed another secret")
	}
}

func TestAC07_RemoteAllowThenDeny_DenyNoPrompt(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", "v")

	e.mustExit(0, "remote", "allow", "NAME")
	if info, _ := e.info("NAME"); !info.RemoteAllowed {
		t.Fatal("remote allow is off after allow")
	}
	if e.calls() != 1 {
		t.Fatalf("allow prompted %d times, want 1", e.calls())
	}
	e.mustExit(0, "remote", "deny", "NAME")
	if info, _ := e.info("NAME"); info.RemoteAllowed {
		t.Fatal("remote allow is on after deny")
	}
	if e.calls() != 1 {
		t.Fatal("deny showed a password dialog")
	}
}

func TestAC08_Passwd_OldRejectedNewWorks(t *testing.T) {
	const newPW = "battery-staple-2"
	e := newInitCLI(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: newPW}, prompt.Answer{Password: newPW})
	e.seed("NAME", "kept")

	e.mustExit(0, "passwd")
	if e.calls() != 3 {
		t.Fatalf("passwd prompted %d times, want 3", e.calls())
	}
	if _, err := e.v.Get(testPW, "NAME"); !errors.Is(err, vault.ErrWrongPassword) {
		t.Fatalf("old password: err = %v, want ErrWrongPassword", err)
	}
	if got, err := e.v.Get(newPW, "NAME"); err != nil || got != "kept" {
		t.Fatalf("new password Get = %q, %v", got, err)
	}
}

func TestAC09_Login_StoresAccountAndShowsHost(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.inputs = []string{"acct-key-xyz"}

	e.mustExit(0, "login", testServer)
	calls := e.fake.Calls()
	if len(calls) != 1 || calls[0].Action != "login" || calls[0].Host != testServer {
		t.Fatalf("prompt calls = %+v; want one login dialog that shows %s", calls, testServer)
	}
	snap, err := e.v.Snapshot()
	if err != nil || snap == nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if !snap.HasAccount() || snap.ServerURL() != testServer {
		t.Fatalf("account = %v, %q", snap.HasAccount(), snap.ServerURL())
	}
	rm, err := e.v.UnlockRemote(testPW)
	if err != nil || rm == nil || rm.AccountKey != "acct-key-xyz" {
		t.Fatalf("UnlockRemote = %+v, %v", rm, err)
	}
}

func TestAC15_Get_OneLogLineWithoutValue(t *testing.T) {
	const value = "logged-value-must-not-appear"
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", value)

	e.mustExit(0, "get", "NAME")
	lines := e.logLines()
	if len(lines) != 1 {
		t.Fatalf("access.log has %d lines, want 1: %v", len(lines), lines)
	}
	if !hasAll(lines[0], "get", "NAME", "cli", "ok") {
		t.Fatalf("log line = %v", lines[0])
	}
	b, _ := os.ReadFile(filepath.Join(e.dir, "access.log"))
	if bytes.Contains(b, []byte(value)) || bytes.Contains(b, []byte(testPW)) {
		t.Fatal("access.log contains the value or the password")
	}
}

// Business rule: password needed for get/update/delete/remote allow/login, not for set/list/remote deny.
func TestRule_PasswordPromptPerCommand(t *testing.T) {
	stored := func(name string) func(e *cliEnv) bool {
		return func(e *cliEnv) bool { _, ok := e.info(name); return ok }
	}
	tests := []struct {
		args   []string
		input  string
		calls  int
		action string
		name   string
		done   func(e *cliEnv) bool
	}{
		{[]string{"set", "NEW_KEY"}, "v", 0, "", "", stored("NEW_KEY")},
		{[]string{"list"}, "", 0, "", "", func(e *cliEnv) bool { return strings.Contains(e.stdout.String(), "NAME") }},
		{[]string{"get", "NAME"}, "", 1, "get", "NAME", func(e *cliEnv) bool { return e.stdout.String() == "v" }},
		{[]string{"update", "NAME"}, "v2", 1, "update", "NAME", func(e *cliEnv) bool { got, _ := e.v.Get(testPW, "NAME"); return got == "v2" }},
		{[]string{"delete", "NAME"}, "", 1, "delete", "NAME", func(e *cliEnv) bool { return !stored("NAME")(e) && stored("OTHER")(e) }},
		{[]string{"remote", "allow", "NAME"}, "", 1, "remote_allow", "NAME", func(e *cliEnv) bool { i, _ := e.info("NAME"); return i.RemoteAllowed }},
		{[]string{"remote", "deny", "OTHER"}, "", 0, "", "", func(e *cliEnv) bool { i, ok := e.info("OTHER"); return ok && !i.RemoteAllowed }},
		{[]string{"login", testServer}, "acct-key", 1, "login", "", func(e *cliEnv) bool { s, _ := e.v.Snapshot(); return s != nil && s.HasAccount() }},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			e := newInitCLI(t, prompt.Answer{Password: testPW})
			e.seed("NAME", "v")
			e.seed("OTHER", "o")
			if err := e.v.RemoteAllow(testPW, "OTHER"); err != nil {
				t.Fatalf("RemoteAllow: %v", err)
			}
			if tt.input != "" {
				e.inputs = []string{tt.input}
			}

			e.mustExit(0, tt.args...)
			if !tt.done(e) {
				t.Fatalf("%v did not take effect", tt.args)
			}
			calls := e.fake.Calls()
			if len(calls) != tt.calls {
				t.Fatalf("prompted %d times, want %d", len(calls), tt.calls)
			}
			if tt.calls == 0 {
				return
			}
			c := calls[0]
			if c.Action != tt.action || c.Channel != "cli" || (tt.name != "" && c.Name != tt.name) {
				t.Fatalf("prompt request = %+v; want action %q name %q channel cli", c, tt.action, tt.name)
			}
		})
	}
}

func TestEC01_InitAgain_FailsNoPromptFileUnchanged(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
	before := e.vaultBytes()

	e.mustExit(1, "init")
	if e.calls() != 0 {
		t.Fatalf("init on an existing vault prompted %d times", e.calls())
	}
	if !bytes.Equal(before, e.vaultBytes()) {
		t.Fatal("vault.json changed")
	}
}

func TestEC02_BeforeInit_FailsWithInitHint(t *testing.T) {
	cmds := [][]string{
		{"set", "NAME"},
		{"list"},
		{"get", "NAME"},
		{"update", "NAME"},
		{"delete", "NAME"},
		{"remote", "allow", "NAME"},
		{"remote", "deny", "NAME"},
		{"login", testServer},
		{"passwd"},
	}
	for _, args := range cmds {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			e := newCLI(t, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW}, prompt.Answer{Password: testPW})
			e.inputs = []string{"v"}

			e.mustExit(1, args...)
			if !strings.Contains(e.stderr.String(), "moadm-vault init") {
				t.Fatalf("stderr has no init hint: %q", e.stderr.String())
			}
			if e.calls() != 0 {
				t.Fatalf("prompted %d times before init", e.calls())
			}
		})
	}
}

func TestEC03_SetDuplicate_FailsWithUpdateHint(t *testing.T) {
	e := newInitCLI(t)
	e.seed("DUP", "first")
	e.inputs = []string{"second"}

	e.mustExit(1, "set", "DUP")
	if !strings.Contains(e.stderr.String(), "moadm-vault update") {
		t.Fatalf("stderr has no update hint: %q", e.stderr.String())
	}
	if got, err := e.v.Get(testPW, "DUP"); err != nil || got != "first" {
		t.Fatalf("Get = %q, %v; want first", got, err)
	}
}

func TestEC04_Set_InvalidNameOrValue_NotStored(t *testing.T) {
	tests := []struct{ name, key, input string }{
		{"bad name", "1BAD", "v"},
		{"long name", "A" + strings.Repeat("b", 64), "v"},
		{"empty value", "GOOD", ""},
		{"value too long", "GOOD", strings.Repeat("x", 8193)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newInitCLI(t)
			e.inputs = []string{tt.input}

			e.mustExit(1, "set", tt.key)
			if list, err := e.v.List(); err != nil || len(list) != 0 {
				t.Fatalf("List = %v, %v; want empty", list, err)
			}
		})
	}
}

func TestEC04_ReadSecretFrom_StdinLimits(t *testing.T) {
	const bom = "\xef\xbb\xbf"
	a := func(n int) string { return strings.Repeat("a", n) }
	tests := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{"8192 bytes + CRLF", a(8192) + "\r\n", a(8192), true},
		{"8193 bytes", a(8193), "", false},
		{"8192 bytes + LF + extra", a(8192) + "\n" + "x", "", false},
		{"BOM + 8192 bytes + CRLF", bom + a(8192) + "\r\n", a(8192), true},
		{"BOM + 8190 bytes + CRLF + extra", bom + a(8190) + "\r\n" + "xyz", "", false},
		{"only one trailing LF removed", "value\n\n", "value\n", true},
		{"empty", "", "", false},
		{"only LF", "\n", "", false},
		{"only CRLF", "\r\n", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "stdin")
			if err := os.WriteFile(path, []byte(tt.input), 0o600); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()

			read := cli.ReadSecretFrom(f)
			if read == nil {
				t.Fatal("ReadSecretFrom returned nil")
			}
			got, err := read()
			if !tt.ok {
				if !errors.Is(err, vault.ErrInvalidValue) {
					t.Fatalf("err = %v, want ErrInvalidValue", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tt.want {
				t.Fatalf("value has %d bytes, want %d", len(got), len(tt.want))
			}
		})
	}
}

func TestEC05_SetWithValueArgument_Rejected(t *testing.T) {
	e := newInitCLI(t)
	e.inputs = []string{"from-stdin"}

	e.mustExit(1, "set", "NAME", "VALUE_IN_ARGS")
	if list, err := e.v.List(); err != nil || len(list) != 0 {
		t.Fatalf("List = %v, %v; want empty", list, err)
	}
}

func TestEC06_MissingName_FailsWithoutPrompt(t *testing.T) {
	cmds := [][]string{
		{"get", "MISSING"},
		{"update", "MISSING"},
		{"delete", "MISSING"},
		{"remote", "allow", "MISSING"},
		{"remote", "deny", "MISSING"},
	}
	for _, args := range cmds {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			e := newInitCLI(t, prompt.Answer{Password: testPW})
			e.inputs = []string{"v"}

			e.mustExit(1, args...)
			if e.calls() != 0 {
				t.Fatalf("prompted %d times for a missing name", e.calls())
			}
		})
	}
}

func TestEC07_WrongPassword_DeniedNoValueLogged(t *testing.T) {
	t.Run("get", func(t *testing.T) {
		e := newInitCLI(t, prompt.Answer{Password: "wrong-password-0"})
		e.seed("NAME", "secret-v")

		e.mustExit(1, "get", "NAME")
		if e.stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", e.stdout.String())
		}
		e.wantLog("get", "NAME", "denied:wrong_password")
	})
	t.Run("delete", func(t *testing.T) {
		e := newInitCLI(t, prompt.Answer{Password: "wrong-password-0"})
		e.seed("NAME", "secret-v")

		e.mustExit(1, "delete", "NAME")
		if _, ok := e.info("NAME"); !ok {
			t.Fatal("delete with a wrong password removed the secret")
		}
		e.wantLog("delete", "NAME", "denied:wrong_password")
	})
}

func TestEC08_PromptCanceledOrTimeout_Denied(t *testing.T) {
	tests := []struct {
		err    error
		result string
	}{
		{prompt.ErrCanceled, "denied:canceled"},
		{prompt.ErrTimeout, "denied:timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.result, func(t *testing.T) {
			e := newInitCLI(t, prompt.Answer{Err: tt.err})
			e.seed("NAME", "secret-v")

			e.mustExit(1, "get", "NAME")
			if e.stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", e.stdout.String())
			}
			e.wantLog("get", "NAME", tt.result)
		})
	}
}

func TestEC09_PromptUnavailable_DeniedWithCause(t *testing.T) {
	stderrFor := func(err error) string {
		e := newInitCLI(t, prompt.Answer{Err: err})
		e.seed("NAME", "secret-v")
		e.mustExit(1, "get", "NAME")
		if e.stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", e.stdout.String())
		}
		return e.stderr.String()
	}

	unavailable := stderrFor(prompt.ErrUnavailable)
	if strings.TrimSpace(unavailable) == "" {
		t.Fatal("no message for an unavailable dialog")
	}
	if unavailable == stderrFor(prompt.ErrCanceled) {
		t.Fatal("unavailable dialog message does not differ from the cancel message")
	}
}

func TestEC10_Passwd_WrongOld_PasswordUnchanged(t *testing.T) {
	const newPW = "battery-staple-2"
	e := newInitCLI(t, prompt.Answer{Password: "wrong-password-0"}, prompt.Answer{Password: newPW}, prompt.Answer{Password: newPW})
	e.seed("NAME", "kept")

	e.mustExit(1, "passwd")
	if got, err := e.v.Get(testPW, "NAME"); err != nil || got != "kept" {
		t.Fatalf("old password Get = %q, %v", got, err)
	}
	if _, err := e.v.Get(newPW, "NAME"); !errors.Is(err, vault.ErrWrongPassword) {
		t.Fatalf("new password: err = %v, want ErrWrongPassword", err)
	}
}

func TestEC11_Update_EditedFlagCleared_WarnsAndLogs(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.seed("NAME", "v1")
	e.editFlag("NAME")
	e.inputs = []string{"v2"}

	e.mustExit(0, "update", "NAME")
	if !strings.Contains(e.stderr.String(), "remote allow") {
		t.Fatalf("stderr has no remote allow hint: %q", e.stderr.String())
	}
	e.wantLog("update", "NAME", "ok:remote_allow_cleared")
	if info, _ := e.info("NAME"); info.RemoteAllowed {
		t.Fatal("remote allow is still on")
	}
}

func TestEC12_CorruptFile_ExitOneNotOverwritten(t *testing.T) {
	e := newInitCLI(t)
	e.seed("NAME", "v")
	path := filepath.Join(e.dir, "vault.json")
	corrupt := []byte(`{"version":1,"recipient":`)
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	e.inputs = []string{"v2"}

	e.mustExit(1, "list")
	e.mustExit(1, "set", "OTHER")
	if !bytes.Equal(e.vaultBytes(), corrupt) {
		t.Fatal("corrupt vault.json was overwritten")
	}
}

func TestEC16_Login_InsecureURL_ExitOneNoPrompt(t *testing.T) {
	e := newInitCLI(t, prompt.Answer{Password: testPW})
	e.inputs = []string{"acct-key"}

	e.mustExit(1, "login", "http://example.com")
	if e.calls() != 0 {
		t.Fatalf("prompted %d times for an insecure address", e.calls())
	}
	snap, err := e.v.Snapshot()
	if err != nil || snap == nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.HasAccount() {
		t.Fatal("account stored for an insecure address")
	}
}
