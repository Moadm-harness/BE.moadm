package mcptool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

type panicRepo struct{ *fakeRepo }

func (panicRepo) List(context.Context, saasinfo.Category) ([]saasinfo.Provider, error) {
	panic("boom: secret detail")
}

func TestF01ToolPanicBecomesInternalError(t *testing.T) {
	cs, logs := connect(t, panicRepo{&fakeRepo{}})

	res := callTool(t, cs, "list_providers", map[string]any{})
	if !res.IsError {
		t.Fatalf("IsError = false, want true")
	}
	if len(res.Content) != 1 {
		t.Fatalf("content len = %d, want 1", len(res.Content))
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok || text.Text != "internal error" {
		t.Fatalf("content = %#v, want text %q", res.Content[0], "internal error")
	}

	out := logs.String()
	for _, want := range []string{"tool panicked", "list_providers", "boom: secret detail", "stack=", "goroutine"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}

	// Why: a recovered panic must leave the session usable for later calls.
	if res := callTool(t, cs, "list_providers", map[string]any{}); !res.IsError {
		t.Fatalf("second call IsError = false, want true")
	}
}
