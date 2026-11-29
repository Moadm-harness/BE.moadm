package vaultmcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestEC13_EC14_SelectSecrets(t *testing.T) {
	e := newMCPEnv(t)
	e.initVault()
	e.set("ALLOWED", "a")
	e.allow("ALLOWED")
	e.set("DENIED", "d")
	e.set("EDITED", "x")
	e.login(testServer, testAcct)
	e.editFlag("EDITED")
	rm, err := e.v.UnlockRemote(testPW)
	if err != nil || rm == nil {
		t.Fatalf("UnlockRemote: %v", err)
	}
	snap, err := e.v.Snapshot()
	if err != nil || snap == nil {
		t.Fatalf("Snapshot: %v", err)
	}
	check := func(t *testing.T, required []string) ([]string, map[string]SecretProblem) {
		ok, problems := selectSecrets(required, snap, rm.MACKey)
		byName := map[string]SecretProblem{}
		for _, p := range problems {
			byName[p.Name] = p
		}
		return ok, byName
	}

	t.Run("AC-13 allowed key is selected", func(t *testing.T) {
		ok, problems := check(t, []string{"ALLOWED"})
		if len(ok) != 1 || ok[0] != "ALLOWED" || len(problems) != 0 {
			t.Fatalf("ok = %v, problems = %v", ok, problems)
		}
	})
	t.Run("EC-13 missing key", func(t *testing.T) {
		ok, problems := check(t, []string{"MISSING"})
		p := problems["MISSING"]
		if len(ok) != 0 || p.Reason != "missing" || !strings.Contains(p.Hint, "moadm-vault set MISSING") {
			t.Fatalf("ok = %v, problem = %+v", ok, p)
		}
	})
	t.Run("EC-14 remote allow off", func(t *testing.T) {
		ok, problems := check(t, []string{"DENIED"})
		p := problems["DENIED"]
		if len(ok) != 0 || p.Reason != "not_allowed" || !strings.Contains(p.Hint, "moadm-vault remote allow DENIED") {
			t.Fatalf("ok = %v, problem = %+v", ok, p)
		}
	})
	t.Run("EC-11 flag edited without MAC", func(t *testing.T) {
		ok, problems := check(t, []string{"EDITED"})
		if len(ok) != 0 || problems["EDITED"].Reason != "not_allowed" {
			t.Fatalf("ok = %v, problems = %v", ok, problems)
		}
	})
	t.Run("all problems are reported", func(t *testing.T) {
		_, problems := check(t, []string{"ALLOWED", "MISSING", "DENIED"})
		if len(problems) != 2 || problems["MISSING"].Name == "" || problems["DENIED"].Name == "" {
			t.Fatalf("problems = %v, want MISSING and DENIED", problems)
		}
	})
}

// Business rule: values sent to the server and the account key never come back to the AI.
func TestAC13_RedactResult(t *testing.T) {
	secrets := []string{"abc", "abcdef", "acct-key-1"}
	redact := func(t *testing.T, res *mcp.CallToolResult) *mcp.CallToolResult {
		t.Helper()
		got := redactResult(res, secrets)
		if got == nil {
			t.Fatal("redactResult returned nil")
		}
		return got
	}

	t.Run("text, structured values and keys", func(t *testing.T) {
		got := redact(t, &mcp.CallToolResult{
			Meta:    mcp.Meta{"echo": "abc"},
			Content: []mcp.Content{&mcp.TextContent{Text: "v=abcdef w=abc k=acct-key-1"}},
			StructuredContent: map[string]any{
				"abcdef-key": "abc",
				"list":       []any{"xabcdefx", map[string]any{"n": "acct-key-1"}},
				"num":        5.0,
			},
		})
		if got.IsError {
			t.Fatal("clean redaction turned into a tool error")
		}
		if text := resultText(got); text != "v=[REDACTED] w=[REDACTED] k=[REDACTED]" {
			t.Fatalf("text = %q", text)
		}
		b, _ := json.Marshal(got.StructuredContent)
		var s map[string]any
		_ = json.Unmarshal(b, &s)
		if s["[REDACTED]-key"] != "[REDACTED]" {
			t.Fatalf("structured = %s", b)
		}
		list, _ := s["list"].([]any)
		if len(list) != 2 || list[0] != "x[REDACTED]x" {
			t.Fatalf("structured list = %s", b)
		}
		if inner, _ := list[1].(map[string]any); inner["n"] != "[REDACTED]" {
			t.Fatalf("nested value = %s", b)
		}
		if s["num"] != 5.0 {
			t.Fatalf("non-string value changed: %s", b)
		}
		if len(got.Meta) != 0 {
			t.Fatalf("result _meta not removed: %v", got.Meta)
		}
		if raw := rawResult(got); strings.Contains(raw, "abc") || strings.Contains(raw, "def") || strings.Contains(raw, "acct-key-1") {
			t.Fatalf("result still has secret text: %s", raw)
		}
	})
	t.Run("error text", func(t *testing.T) {
		got := redact(t, &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad key abcdef"}}})
		if !got.IsError || resultText(got) != "bad key [REDACTED]" {
			t.Fatalf("IsError=%v text=%q", got.IsError, resultText(got))
		}
	})
	t.Run("keys collide after redaction", func(t *testing.T) {
		got := redact(t, &mcp.CallToolResult{StructuredContent: map[string]any{"Xabc": 1.0, "Xabcdef": 2.0}})
		if !got.IsError || strings.Contains(rawResult(got), "abc") {
			t.Fatalf("IsError=%v result=%s", got.IsError, rawResult(got))
		}
	})
	t.Run("non-text content", func(t *testing.T) {
		got := redact(t, &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "ok"},
			&mcp.ImageContent{Data: []byte("abc"), MIMEType: "image/png"},
		}})
		if !got.IsError {
			t.Fatal("image content was passed through")
		}
		for _, c := range got.Content {
			if _, ok := c.(*mcp.ImageContent); ok {
				t.Fatal("image content kept in the tool error")
			}
		}
	})
}
