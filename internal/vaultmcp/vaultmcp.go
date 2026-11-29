package vaultmcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/contract"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	toolList        = "vault_list_secrets"
	toolGet         = "vault_get_secret"
	channel         = "mcp"
	methodToolsList = "tools/list"
	implName        = "moadm-vault"
	implVersion     = "0.1.0"
	namePlace       = "<이름>"
	defaultListWait = 15 * time.Second
	defaultCooldown = 30 * time.Second
	instructions    = "비밀값의 이름은 vault_list_secrets로 확인합니다. 원문은 꼭 필요할 때만 vault_get_secret으로 요청하십시오 (호출마다 사용자가 PC의 창에서 승인해야 합니다). " +
		"Moadm 서버 도구는 사용자가 서버 전송을 허용한 비밀값을 자동으로 붙여서 보냅니다."
)

// RemoteSession is a connection to the Moadm server MCP.
type RemoteSession interface {
	ListTools(ctx context.Context) ([]*mcp.Tool, error)
	CallTool(ctx context.Context, name string, args json.RawMessage, secrets map[string]string) (*mcp.CallToolResult, error)
	Close() error
}

// RemoteDialer connects to the server MCP with the account key as Bearer token.
type RemoteDialer func(ctx context.Context, serverURL, accountKey string) (RemoteSession, error)

// Deps are the dependencies of the local MCP server.
type Deps struct {
	Vault          *vault.Vault
	Guard          *access.Guard
	Dial           RemoteDialer
	ListWait       time.Duration
	PromptCooldown time.Duration
	Now            func() time.Time
}

type phase int

const (
	phaseIdle phase = iota
	phaseConnecting
	phaseConnected
	phaseFailed
)

// Server is the local MCP server of moadm-vault.
type Server struct {
	d      Deps
	mcp    *mcp.Server
	bg     context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// Why: one extra dialog at a time, and the cache is checked again after waiting, so concurrent calls share it.
	cacheMu sync.Mutex

	mu              sync.Mutex
	closed          bool
	phase           phase
	reason          string
	quiet           bool
	attempt         chan struct{}
	material        *vault.RemoteMaterial
	materialHash    [32]byte
	session         RemoteSession
	remote          map[string][]string
	cooldownUntil   time.Time
	lockedRecipient string
	lockedHash      [32]byte
	tamperedHash    *[32]byte
}

// New returns the local MCP server. When ctx ends, background connects stop.
func New(ctx context.Context, d Deps) *Server {
	if d.ListWait <= 0 {
		d.ListWait = defaultListWait
	}
	if d.PromptCooldown <= 0 {
		d.PromptCooldown = defaultCooldown
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	bg, cancel := context.WithCancel(ctx)
	s := &Server{d: d, bg: bg, cancel: cancel, remote: map[string][]string{}}
	s.mcp = mcp.NewServer(&mcp.Implementation{Name: implName, Version: implVersion}, &mcp.ServerOptions{Instructions: instructions})
	s.mcp.AddTool(&mcp.Tool{
		Name:        toolList,
		Description: "등록한 비밀값의 이름, 서버 전송 허용 여부, Moadm 서버 연결 상태를 보여 줍니다. 값은 반환하지 않고 비밀번호 창도 뜨지 않습니다.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, s.listSecrets)
	s.mcp.AddTool(&mcp.Tool{
		Name:        toolGet,
		Description: "비밀값의 원문을 반환합니다. 호출할 때마다 사용자의 PC에 비밀번호 창이 뜨고, 사용자가 비밀번호를 입력해야 합니다.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"name": map[string]any{"type": "string", "description": "비밀값의 이름"}},
			"required":   []string{"name"},
		},
	}, s.getSecret)
	s.mcp.AddReceivingMiddleware(s.beforeToolsList)
	return s
}

// MCP returns the MCP server to connect to a transport.
func (s *Server) MCP() *mcp.Server {
	return s.mcp
}

// Close closes the remote session and waits for background work to end.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	sess := s.session
	s.session = nil
	s.mu.Unlock()

	s.cancel()
	s.wg.Wait()
	if sess != nil {
		return sess.Close()
	}
	return nil
}

type secretOut struct {
	Name          string `json:"name"`
	RemoteAllowed bool   `json:"remoteAllowed"`
}

type remoteOut struct {
	Connected bool   `json:"connected"`
	Reason    string `json:"reason"`
	Hint      string `json:"hint,omitempty"`
}

type listOutput struct {
	Secrets []secretOut `json:"secrets"`
	Remote  remoteOut   `json:"remote"`
}

func (s *Server) listSecrets(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	out := listOutput{Secrets: []secretOut{}}
	infos, err := s.d.Vault.List()
	var snap *vault.Snapshot
	if err == nil {
		snap, err = s.d.Vault.Snapshot()
	}
	if errors.Is(err, vault.ErrNotInitialized) {
		out.Remote = status(reasonNotInitialized, false)
		return jsonResult(out), nil
	}
	if err != nil {
		return toolError(toolMessage(err, "")), nil
	}

	s.mu.Lock()
	material := s.material
	out.Remote = s.statusLocked(snap)
	if s.phase == phaseFailed && s.reason == reasonUnreachable && material != nil && s.attempt == nil && !s.closed {
		// Why: only the dialog-free reconnect may start here; a list call never opens a password dialog.
		s.startAttemptLocked()
	}
	s.mu.Unlock()

	for _, i := range infos {
		allowed := i.RemoteAllowed
		if material != nil {
			allowed = snap.RemoteAllowedVerified(i.Name, material.MACKey)
		}
		out.Secrets = append(out.Secrets, secretOut{Name: i.Name, RemoteAllowed: allowed})
	}
	return jsonResult(out), nil
}

type getInput struct {
	Name string `json:"name"`
}

type getOutput struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (s *Server) getSecret(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var in getInput
	if args := req.Params.Arguments; len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return toolError("인자는 {\"name\": \"<비밀값 이름>\"} 형식이어야 합니다"), nil
		}
	}
	ok, err := s.d.Vault.Initialized()
	if err != nil {
		return toolError(toolMessage(err, "")), nil
	}
	if !ok {
		return toolError(vault.ErrNotInitialized.Error()), nil
	}
	if !contract.ValidName(in.Name) {
		return toolError(vault.ErrInvalidName.Error()), nil
	}

	var value string
	emitted := false
	err = s.d.Guard.Do(ctx, access.Op{
		Action:  "get",
		Name:    in.Name,
		Channel: channel,
		Precheck: func() error {
			has, err := s.d.Vault.Has(in.Name)
			if err != nil {
				return err
			}
			if !has {
				return vault.ErrNotFound
			}
			return nil
		},
		Run: func(pw string) (string, error) {
			v, err := s.d.Vault.Get(pw, in.Name)
			value = v
			return "", err
		},
		ExposesValue: true,
		Emit:         func() error { emitted = true; return nil },
	})
	if err != nil || !emitted {
		return toolError(toolMessage(err, in.Name)), nil
	}
	return jsonResult(getOutput{Name: in.Name, Value: value}), nil
}

func toolMessage(err error, name string) string {
	if err == nil {
		return "요청을 처리하지 못했습니다"
	}
	if msg := prompt.Message(err); msg != "" {
		return msg
	}
	msg := err.Error()
	if name != "" {
		msg = strings.ReplaceAll(msg, namePlace, name)
	}
	return msg
}

func toolError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}

func jsonResult(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return toolError("결과를 만들지 못했습니다")
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}, StructuredContent: v}
}
