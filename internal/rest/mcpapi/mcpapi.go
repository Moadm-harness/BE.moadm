package mcpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSpec is one server tool and the secret names it requires.
type ToolSpec struct {
	Tool            *mcp.Tool
	RequiredSecrets []string
	Handler         func(ctx context.Context, req *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error)
}

// Config configures the MCP handler.
type Config struct {
	Tools  []ToolSpec
	Logger *slog.Logger
}

// New returns the MCP Streamable HTTP handler. It does no authentication.
func New(c Config) http.Handler {
	return nil
}

// DiagTool returns the vault_check diagnostic tool.
func DiagTool() ToolSpec {
	return ToolSpec{}
}
