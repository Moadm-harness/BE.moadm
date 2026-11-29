package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/cli"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	testPW     = "correct-horse-1"
	testServer = "https://moadm.example.com"
)

// Why: noon UTC keeps the same calendar date in every common time zone for the list output check.
var fixedNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type cliEnv struct {
	t         *testing.T
	dir       string
	v         *vault.Vault
	fake      *prompt.Fake
	inputs    []string
	readCalls int
	stdout    bytes.Buffer
	stderr    bytes.Buffer
}

// newCLI returns an environment whose vault is not initialized yet.
func newCLI(t *testing.T, answers ...prompt.Answer) *cliEnv {
	t.Helper()
	e := &cliEnv{t: t, dir: t.TempDir(), fake: prompt.NewFake(answers...)}
	e.v = vault.Open(vault.Options{Dir: e.dir, ScryptLogN: 10, Now: func() time.Time { return fixedNow }})
	return e
}

// newInitCLI returns an environment with an initialized vault (set up without the CLI).
func newInitCLI(t *testing.T, answers ...prompt.Answer) *cliEnv {
	t.Helper()
	e := newCLI(t, answers...)
	if err := e.v.Init(testPW); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return e
}

func (e *cliEnv) seed(name, value string) {
	e.t.Helper()
	if err := e.v.Set(name, value); err != nil {
		e.t.Fatalf("Set(%s): %v", name, err)
	}
}

func (e *cliEnv) readSecret() (string, error) {
	e.readCalls++
	if len(e.inputs) == 0 {
		return "", errors.New("no input")
	}
	s := e.inputs[0]
	e.inputs = e.inputs[1:]
	return s, nil
}

// run executes one command with fresh stdout and stderr buffers.
func (e *cliEnv) run(args ...string) int {
	e.t.Helper()
	e.stdout.Reset()
	e.stderr.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	guard := &access.Guard{
		Vault:    e.v,
		Prompter: e.fake,
		Audit:    audit.NewFileLogger(e.dir),
		Now:      func() time.Time { return fixedNow },
		Stderr:   &e.stderr,
	}
	return cli.Run(ctx, args, cli.Deps{
		Vault:      e.v,
		Guard:      guard,
		ReadSecret: e.readSecret,
		Stdout:     &e.stdout,
		Stderr:     &e.stderr,
	})
}

func (e *cliEnv) mustExit(code int, args ...string) {
	e.t.Helper()
	if got := e.run(args...); got != code {
		e.t.Fatalf("%v: exit %d, want %d (stderr: %s)", args, got, code, e.stderr.String())
	}
}

func (e *cliEnv) calls() int { return len(e.fake.Calls()) }

func (e *cliEnv) info(name string) (vault.Info, bool) {
	e.t.Helper()
	list, err := e.v.List()
	if err != nil {
		e.t.Fatalf("List: %v", err)
	}
	for _, i := range list {
		if i.Name == name {
			return i, true
		}
	}
	return vault.Info{}, false
}

func (e *cliEnv) vaultBytes() []byte {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, "vault.json"))
	if err != nil {
		e.t.Fatalf("read vault.json: %v", err)
	}
	return b
}

// logLines returns each access.log line as a flat list of its string values.
func (e *cliEnv) logLines() [][]string {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, "access.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		e.t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var m any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			e.t.Fatalf("access.log line is not JSON: %q", line)
		}
		var vals []string
		flatten(m, &vals)
		out = append(out, vals)
	}
	return out
}

func (e *cliEnv) wantLog(want ...string) {
	e.t.Helper()
	for _, l := range e.logLines() {
		if hasAll(l, want...) {
			return
		}
	}
	e.t.Fatalf("access.log has no line with %v: %v", want, e.logLines())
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
		found := false
		for _, v := range vals {
			if v == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// editFlag sets remoteAllowed=true in vault.json without a MAC, like a user with a shell.
func (e *cliEnv) editFlag(name string) {
	e.t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.vaultBytes(), &m); err != nil {
		e.t.Fatal(err)
	}
	secrets, _ := m["secrets"].(map[string]any)
	entry, ok := secrets[name].(map[string]any)
	if !ok {
		e.t.Fatalf("vault.json has no secret %q", name)
	}
	entry["remoteAllowed"] = true
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(e.dir, "vault.json"), b, 0o600); err != nil {
		e.t.Fatal(err)
	}
}
