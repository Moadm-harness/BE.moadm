package access_test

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
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	testPW    = "correct-horse-1"
	testValue = "the-secret-value-42"
)

var fixedNow = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

type env struct {
	dir    string
	v      *vault.Vault
	fake   *prompt.Fake
	guard  *access.Guard
	stderr bytes.Buffer
}

func newEnv(t *testing.T, answers ...prompt.Answer) *env {
	t.Helper()
	e := &env{dir: t.TempDir(), fake: prompt.NewFake(answers...)}
	e.v = vault.Open(vault.Options{Dir: e.dir, ScryptLogN: 10, Now: func() time.Time { return fixedNow }})
	if err := e.v.Init(testPW); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := e.v.Set("NAME", testValue); err != nil {
		t.Fatalf("Set: %v", err)
	}
	e.guard = &access.Guard{
		Vault:    e.v,
		Prompter: e.fake,
		Audit:    audit.NewFileLogger(e.dir),
		Now:      func() time.Time { return fixedNow },
		Stderr:   &e.stderr,
	}
	return e
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// getOp mirrors the get command: check the name, decrypt, then emit the value.
func (e *env) getOp(name string, emitted *string) access.Op {
	var value string
	return access.Op{
		Action:  "get",
		Name:    name,
		Channel: "cli",
		Precheck: func() error {
			ok, err := e.v.Has(name)
			if err != nil {
				return err
			}
			if !ok {
				return vault.ErrNotFound
			}
			return nil
		},
		Run: func(pw string) (string, error) {
			v, err := e.v.Get(pw, name)
			value = v
			return "", err
		},
		ExposesValue: true,
		Emit:         func() error { *emitted = value; return nil },
	}
}

// logLines returns the decoded lines of access.log as flat string-value lists.
func logLines(t *testing.T, dir string) [][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "access.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var m any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("access.log line is not JSON: %q", line)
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

func has(vals []string, want ...string) bool {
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

func wantOneLine(t *testing.T, dir string, want ...string) {
	t.Helper()
	lines := logLines(t, dir)
	if len(lines) != 1 {
		t.Fatalf("access.log has %d lines, want 1: %v", len(lines), lines)
	}
	if !has(lines[0], want...) {
		t.Fatalf("access.log line %v does not have %v", lines[0], want)
	}
}

func TestAC15_Do_Success_OneLineNoValue(t *testing.T) {
	e := newEnv(t, prompt.Answer{Password: testPW})
	var emitted string

	if err := e.guard.Do(testCtx(t), e.getOp("NAME", &emitted)); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if emitted != testValue {
		t.Fatalf("emitted %q, want the value", emitted)
	}
	calls := e.fake.Calls()
	if len(calls) != 1 || calls[0].Action != "get" || calls[0].Name != "NAME" || calls[0].Channel != "cli" {
		t.Fatalf("prompt calls = %+v", calls)
	}
	wantOneLine(t, e.dir, "get", "NAME", "cli", "ok")
	b, _ := os.ReadFile(filepath.Join(e.dir, "access.log"))
	if bytes.Contains(b, []byte(testValue)) || bytes.Contains(b, []byte(testPW)) {
		t.Fatal("access.log contains the value or the password")
	}
}

// Business rule ([Assumption]): if the access record cannot be written, the value is not exposed.
func TestAC15_Do_AuditFails_ValueNotEmitted(t *testing.T) {
	t.Run("exposes value", func(t *testing.T) {
		e := newEnv(t, prompt.Answer{Password: testPW})
		e.guard.Audit = failingLogger{}
		emitted := ""

		if err := e.guard.Do(testCtx(t), e.getOp("NAME", &emitted)); err == nil {
			t.Fatal("Do succeeded although the access record failed")
		}
		if emitted != "" {
			t.Fatal("value was emitted although the access record failed")
		}
	})
	t.Run("does not expose value", func(t *testing.T) {
		e := newEnv(t, prompt.Answer{Password: testPW})
		e.guard.Audit = failingLogger{}
		ran := false
		op := access.Op{
			Action: "delete", Name: "NAME", Channel: "cli",
			Run: func(pw string) (string, error) { ran = true; return "", e.v.Delete(pw, "NAME") },
		}

		if err := e.guard.Do(testCtx(t), op); err != nil {
			t.Fatalf("Do: %v", err)
		}
		if !ran {
			t.Fatal("Run was not called")
		}
		if e.stderr.Len() == 0 {
			t.Fatal("no warning on stderr for the failed access record")
		}
	})
}

type failingLogger struct{}

func (failingLogger) Write(audit.Entry) error { return errors.New("disk full") }

func TestEC06_Do_PrecheckFails_NoPrompt(t *testing.T) {
	e := newEnv(t)
	var emitted string

	err := e.guard.Do(testCtx(t), e.getOp("MISSING", &emitted))
	if !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if n := len(e.fake.Calls()); n != 0 {
		t.Fatalf("prompt shown %d times for a missing name", n)
	}
	wantOneLine(t, e.dir, "get", "MISSING", "error:not_found")
}

func TestEC07_Do_WrongPassword_DeniedAndLogged(t *testing.T) {
	e := newEnv(t, prompt.Answer{Password: "wrong-password-0"})
	var emitted string

	err := e.guard.Do(testCtx(t), e.getOp("NAME", &emitted))
	if !errors.Is(err, vault.ErrWrongPassword) {
		t.Fatalf("err = %v, want ErrWrongPassword", err)
	}
	if emitted != "" {
		t.Fatal("value emitted with a wrong password")
	}
	wantOneLine(t, e.dir, "get", "NAME", "denied:wrong_password")
}

func TestEC08_Do_PromptCanceledOrTimeout_Denied(t *testing.T) {
	tests := []struct {
		err    error
		result string
	}{
		{prompt.ErrCanceled, "denied:canceled"},
		{prompt.ErrTimeout, "denied:timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.result, func(t *testing.T) {
			e := newEnv(t, prompt.Answer{Err: tt.err})
			var emitted string
			ran := false
			op := e.getOp("NAME", &emitted)
			inner := op.Run
			op.Run = func(pw string) (string, error) { ran = true; return inner(pw) }

			err := e.guard.Do(testCtx(t), op)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if ran || emitted != "" {
				t.Fatal("operation ran after the dialog failed")
			}
			wantOneLine(t, e.dir, "get", "NAME", tt.result)
		})
	}
}

func TestEC09_Do_PromptUnavailable_Denied(t *testing.T) {
	e := newEnv(t, prompt.Answer{Err: prompt.ErrUnavailable})
	var emitted string

	err := e.guard.Do(testCtx(t), e.getOp("NAME", &emitted))
	if !errors.Is(err, prompt.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if emitted != "" {
		t.Fatal("value emitted without a dialog")
	}
	wantOneLine(t, e.dir, "get", "NAME", "denied:unavailable")
}
