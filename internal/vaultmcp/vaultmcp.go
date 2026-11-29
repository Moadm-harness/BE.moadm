package vaultmcp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

// RemoteSession is a connection to the Moadm server MCP.
type RemoteSession interface {
	ListTools(ctx context.Context) ([]*mcp.Tool, error)
	CallTool(ctx context.Context, name string, args json.RawMessage, secrets map[string]string) (*mcp.CallToolResult, error)
	Close() error
}

// RemoteDialer connects to the server MCP with the account key as Bearer token.
type RemoteDialer func(ctx context.Context, serverURL, accountKey string) (RemoteSession, error)

// NewHTTPDialer returns the Streamable HTTP RemoteDialer.
func NewHTTPDialer() RemoteDialer {
	return nil
}

// Deps are the dependencies of the local MCP server.
type Deps struct {
	Vault          *vault.Vault
	Guard          *access.Guard
	Dial           RemoteDialer
	ListWait       time.Duration
	PromptCooldown time.Duration
	Now            func() time.Time
}

// Server is the local MCP server of moadm-vault.
type Server struct{}

// New returns the local MCP server. When ctx ends, background connects stop.
func New(ctx context.Context, d Deps) *Server {
	return &Server{}
}

// MCP returns the MCP server to connect to a transport.
func (s *Server) MCP() *mcp.Server {
	return nil
}

// Close closes the remote session and waits for background work to end.
func (s *Server) Close() error {
	return nil
}

// SecretProblem tells why a required secret cannot be sent.
type SecretProblem struct{ Name, Reason, Hint string }

func selectSecrets(required []string, snap *vault.Snapshot, macKey []byte) (ok []string, problems []SecretProblem) {
	return nil, nil
}

func redactResult(res *mcp.CallToolResult, secrets []string) *mcp.CallToolResult {
	return nil
}
