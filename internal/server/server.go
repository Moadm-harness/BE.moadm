package server

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSpec is one server tool and the secret names it requires.
type ToolSpec struct {
	Tool            *mcp.Tool
	RequiredSecrets []string
	Handler         func(ctx context.Context, req *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error)
}

// Config configures the server handler.
type Config struct {
	Verifier auth.TokenVerifier
	Tools    []ToolSpec
	Logger   *slog.Logger
}

// New returns the HTTP handler that serves POST /mcp.
func New(c Config) http.Handler {
	return nil
}

// StaticTokenVerifier accepts only token. Other tokens fail with auth.ErrInvalidToken.
func StaticTokenVerifier(token string) auth.TokenVerifier {
	return nil
}

// DiagTool returns the vault_check diagnostic tool.
func DiagTool() ToolSpec {
	return ToolSpec{}
}
