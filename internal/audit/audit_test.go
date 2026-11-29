package audit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/audit"
)

// stringValues flattens all string values of a decoded JSON line.
func stringValues(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case []any:
		for _, e := range x {
			stringValues(e, out)
		}
	case map[string]any:
		for _, e := range x {
			stringValues(e, out)
		}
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

func TestAC15_FileLogger_OneJSONLinePerWrite(t *testing.T) {
	// Why: the logger must create a missing folder itself.
	dir := filepath.Join(t.TempDir(), "nested", "moadm-vault")
	l := audit.NewFileLogger(dir)
	if l == nil {
		t.Fatal("NewFileLogger returned nil")
	}
	kst := time.FixedZone("KST", 9*3600)
	entries := []audit.Entry{
		{Time: time.Date(2026, 11, 29, 19, 0, 0, 0, kst), Action: "get", Names: []string{"API_KEY"}, Channel: "cli", Result: "ok"},
		{Time: time.Date(2026, 11, 29, 19, 1, 0, 0, kst), Action: "remote_send", Names: []string{"A_KEY", "B_KEY"}, Channel: "mcp", Result: "denied:canceled"},
	}
	for _, e := range entries {
		if err := l.Write(e); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}

	b, err := os.ReadFile(filepath.Join(dir, "access.log"))
	if err != nil {
		t.Fatalf("read access.log: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != len(entries) {
		t.Fatalf("access.log has %d lines, want %d:\n%s", len(lines), len(entries), b)
	}
	for i, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %d is not JSON: %v", i, err)
		}
		var vals []string
		stringValues(m, &vals)
		e := entries[i]
		for _, want := range append([]string{e.Action, e.Channel, e.Result}, e.Names...) {
			if !contains(vals, want) {
				t.Errorf("line %d has no %q: %s", i, want, line)
			}
		}
		wantTime := e.Time.UTC().Format(time.RFC3339)
		if !contains(vals, wantTime) {
			t.Errorf("line %d has no UTC RFC3339 time %q: %s", i, wantTime, line)
		}
	}
}
