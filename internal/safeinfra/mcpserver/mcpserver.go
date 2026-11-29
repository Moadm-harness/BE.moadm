package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
	"unicode/utf8"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

const (
	scope              = "mcp"
	callTimeout        = 30 * time.Second
	maxAuditArgsLength = 2048

	codeInvalidArgument    = string(cloud.CodeInvalidArgument)
	codeSubscription       = "SUBSCRIPTION_REQUIRED"
	codeSubscriptionDown   = "SUBSCRIPTION_CHECK_UNAVAILABLE"
	codeCredentialNotFound = "CREDENTIAL_NOT_FOUND" //nolint:gosec // Why: an error code, not a credential.
	codeUnreadable         = "CREDENTIAL_UNREADABLE"
	codeBlocked            = "CRITICAL_OPERATION_BLOCKED"
	codeInternal           = "INTERNAL_ERROR"
)

// ErrInvalidToken is returned by a BearerVerifier for a token that is unknown, expired, revoked or for another resource.
var ErrInvalidToken = errors.New("mcpserver: invalid bearer token")

var errNoProvider = errors.New("mcpserver: no provider for the credential")

// BearerVerifier checks an MCP access token and returns its user and expiry.
type BearerVerifier func(ctx context.Context, token string) (userID string, expiresAt time.Time, err error)

// CredentialLookup finds a user's credential by alias without decrypting it.
type CredentialLookup interface {
	Lookup(ctx context.Context, userID, alias string) (cloud.Ref, error)
}

// CredentialDecrypter decrypts a credential found by Lookup.
type CredentialDecrypter interface {
	Decrypt(ctx context.Context, ref cloud.Ref) (cloud.Credentials, error)
}

const (
	OutcomeBlocked = "blocked"
	OutcomeSuccess = "success"
	OutcomeFailed  = "failed"
)

// AuditEntry is one blocked critical call or one light write call. ErrorCode is empty unless Outcome is failed.
type AuditEntry struct {
	UserID          string
	ToolName        string
	CredentialAlias string
	Arguments       string
	CreatedAt       time.Time
	Outcome         string
	ErrorCode       string
}

// AuditRecorder stores audit entries.
type AuditRecorder interface {
	Record(ctx context.Context, entry AuditEntry) error
}

// Config holds what the MCP endpoint needs. All fields are required except GCP; without it GCP keys find no provider.
type Config struct {
	ResourceMetadataURL string
	Verify              BearerVerifier
	Subscription        subscription.Checker
	Lookup              CredentialLookup
	Decrypter           CredentialDecrypter
	Providers           map[string]cloud.Provider
	GCP                 cloud.GCPProvider
	Audit               AuditRecorder
	CursorKey           []byte
	Now                 func() time.Time
	Logger              *slog.Logger
}

type server struct {
	cfg    Config
	cursor cursorSigner
}

// NewHandler returns the /mcp handler: bearer check, then a stateless Streamable HTTP MCP server.
func NewHandler(cfg Config) (http.Handler, error) {
	if cfg.Verify == nil || cfg.Subscription == nil || cfg.Lookup == nil || cfg.Decrypter == nil ||
		len(cfg.Providers) == 0 || cfg.Audit == nil || cfg.Now == nil || cfg.Logger == nil || len(cfg.CursorKey) == 0 {
		return nil, errors.New("mcpserver: incomplete config")
	}
	s := &server{cfg: cfg, cursor: cursorSigner{key: cfg.CursorKey}}
	srv := mcp.NewServer(&mcp.Implementation{Name: "safeinfra", Title: "Safe Infra MCP", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: "AWS and GCP tools. Every call needs credential_alias (a key registered in Safe Infra) and region. " +
			"List tools return next_cursor; call again with it while it is not null. " +
			"Tag, label and start tools change resources at once and are recorded in the audit log; they never delete a tag or label. " +
			"Critical tools (stop, terminate, delete) never run: they return CRITICAL_OPERATION_BLOCKED and do not call the cloud.",
	})
	for _, def := range tools {
		srv.AddTool(def.tool(), s.handler(def))
	}
	// Why: stateless mode builds a session per request, so a session cannot outlive or change its token user.
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: httpx.MaxBodyBytes})
	bearer := sdkauth.RequireBearerToken(s.verifyBearer, &sdkauth.RequireBearerTokenOptions{
		ResourceMetadataURL: cfg.ResourceMetadataURL,
		Scopes:              []string{scope},
	})
	return bearer(streamable), nil
}

func (s *server) verifyBearer(ctx context.Context, raw string, _ *http.Request) (*sdkauth.TokenInfo, error) {
	userID, expiresAt, err := s.cfg.Verify(ctx, raw)
	if errors.Is(err, ErrInvalidToken) {
		return nil, fmt.Errorf("%w: the access token is invalid or expired", sdkauth.ErrInvalidToken)
	}
	if err != nil {
		s.cfg.Logger.Error("bearer token check failed", "error", err)
		return nil, errors.New("the access token could not be checked")
	}
	return &sdkauth.TokenInfo{UserID: userID, Expiration: expiresAt, Scopes: []string{scope}}, nil
}

func (s *server) handler(def toolDef) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		var userID string
		if req.Extra != nil && req.Extra.TokenInfo != nil {
			userID = req.Extra.TokenInfo.UserID
		}
		var raw json.RawMessage
		if req.Params != nil {
			raw = req.Params.Arguments
		}
		return s.call(ctx, def, userID, raw), nil
	}
}

// Why: the order is fixed (user, subscription, arguments, alias, risk) so that a critical tool never
// reaches the cloud and an unknown alias is reported before any risk-specific step.
func (s *server) call(ctx context.Context, def toolDef, userID string, raw json.RawMessage) *mcp.CallToolResult {
	if userID == "" {
		return errorResult(codeInternal, "the request has no authenticated user")
	}
	allowed, err := s.cfg.Subscription.Allow(ctx, userID, def.name)
	if errors.Is(err, subscription.ErrUnavailable) {
		s.cfg.Logger.Warn("subscription check unavailable", "tool", def.name, "user_id", userID)
		return errorResult(codeSubscriptionDown, "the subscription could not be checked because the billing service is unavailable; try again later")
	}
	if err != nil {
		s.cfg.Logger.Error("subscription check failed", "tool", def.name, "user_id", userID, "error", err)
		return errorResult(codeInternal, "the subscription could not be checked; try again later")
	}
	if !allowed {
		return errorResult(codeSubscription, "an active subscription is required to use "+def.name)
	}
	args, err := parseArgs(def, raw)
	if err != nil {
		return errorResult(codeInvalidArgument, err.Error())
	}
	ref, err := s.cfg.Lookup.Lookup(ctx, userID, args.alias)
	if errors.Is(err, cloud.ErrCredentialNotFound) || (err == nil && ref.Provider != def.provider) {
		return errorResult(codeCredentialNotFound, "no "+def.provider+" key with alias "+args.alias+" is registered for this user")
	}
	if err != nil {
		s.cfg.Logger.Error("credential lookup failed", "tool", def.name, "user_id", userID, "error", err)
		return errorResult(codeInternal, "the credential could not be loaded; try again later")
	}
	switch def.risk {
	case RiskCritical:
		return s.block(ctx, def, userID, args.alias, raw)
	case RiskRead:
		return s.read(ctx, def, userID, ref, args)
	case RiskLightWrite:
		return s.write(ctx, def, userID, ref, args, raw)
	default:
		return errorResult(codeInternal, def.name+" has no handler")
	}
}

func (s *server) block(ctx context.Context, def toolDef, userID, alias string, raw json.RawMessage) *mcp.CallToolResult {
	p := providers[def.provider]
	s.record(ctx, AuditEntry{UserID: userID, ToolName: def.name, CredentialAlias: alias, Arguments: auditArguments(raw),
		CreatedAt: s.cfg.Now(), Outcome: OutcomeBlocked})
	return errorResult(codeBlocked, def.name+" is a critical operation and is blocked. Safe Infra MCP did not call "+p.label+" and "+
		"nothing was changed. If this change is really intended, the account owner must do it directly in "+p.console+
		" after checking its impact. This attempt was recorded in the audit log.")
}

func (s *server) read(ctx context.Context, def toolDef, userID string, ref cloud.Ref, args toolArgs) *mcp.CallToolResult {
	bind := cursorBinding{tool: def.name, userID: userID, credentialID: ref.ID, region: args.region}
	if args.cursor != nil {
		if !s.cursor.verify(bind, *args.cursor) {
			return errorResult(codeInvalidArgument, errBadCursor.Error())
		}
		args.page.Token, args.page.Skip = args.cursor.state.Token, args.cursor.state.Skip
	}
	result, next, terr := s.invoke(ctx, def, ref, args)
	if terr != nil {
		return errorResult(terr.Code, terr.Message)
	}
	if def.args != listArgs {
		return okResult(result)
	}
	var cursor *string
	if next != nil {
		c := s.cursor.encode(bind, *next)
		cursor = &c
	}
	return okResult(listResult{Items: result, NextCursor: cursor})
}

// Why: every call that passed the alias check is recorded with its outcome, including a failed decrypt.
func (s *server) write(ctx context.Context, def toolDef, userID string, ref cloud.Ref, args toolArgs, raw json.RawMessage) *mcp.CallToolResult {
	result, _, terr := s.invoke(ctx, def, ref, args)
	entry := AuditEntry{UserID: userID, ToolName: def.name, CredentialAlias: args.alias, Arguments: auditArguments(raw),
		CreatedAt: s.cfg.Now(), Outcome: OutcomeSuccess}
	if terr != nil {
		entry.Outcome, entry.ErrorCode = OutcomeFailed, terr.Code
	}
	s.record(ctx, entry)
	if terr != nil {
		return errorResult(terr.Code, terr.Message)
	}
	return okResult(result)
}

func (s *server) record(ctx context.Context, entry AuditEntry) {
	// Why: the audit row must be written even if the client disconnects or the call deadline passes.
	if err := s.cfg.Audit.Record(context.WithoutCancel(ctx), entry); err != nil {
		s.cfg.Logger.Error("audit log write failed", "tool", entry.ToolName, "user_id", entry.UserID, "error", err)
	}
}

func (s *server) invoke(ctx context.Context, def toolDef, ref cloud.Ref, args toolArgs) (any, *cloud.PageNext, *toolError) {
	cred, err := s.cfg.Decrypter.Decrypt(ctx, ref)
	switch {
	case errors.Is(err, cloud.ErrCredentialNotFound):
		return nil, nil, &toolError{Code: codeCredentialNotFound, Message: "the key with alias " + args.alias + " was deleted"}
	case errors.Is(err, cloud.ErrCredentialUnreadable):
		return nil, nil, &toolError{Code: codeUnreadable, Message: "the stored key cannot be read; delete it and register it again"}
	case err != nil:
		s.cfg.Logger.Error("credential decrypt failed", "tool", def.name, "credential_id", ref.ID, "error", err)
		return nil, nil, &toolError{Code: codeInternal, Message: "the credential could not be loaded; try again later"}
	}
	sess, err := s.open(ctx, ref, cred, args.region)
	if errors.Is(err, errNoProvider) {
		return nil, nil, &toolError{Code: codeCredentialNotFound, Message: "no provider for the key with alias " + args.alias}
	}
	if err != nil {
		return nil, nil, s.providerError(ctx, def, err)
	}
	result, next, err := def.run(ctx, sess, args)
	if err != nil {
		return nil, nil, s.providerError(ctx, def, err)
	}
	return result, next, nil
}

func (s *server) open(ctx context.Context, ref cloud.Ref, cred cloud.Credentials, region string) (any, error) {
	if ref.Provider == cloud.ProviderGCP {
		if s.cfg.GCP == nil {
			return nil, errNoProvider
		}
		return s.cfg.GCP.Open(ctx, cred, region)
	}
	provider, ok := s.cfg.Providers[ref.Provider]
	if !ok {
		return nil, errNoProvider
	}
	return provider.Open(ctx, cred, region)
}

func (s *server) providerError(ctx context.Context, def toolDef, err error) *toolError {
	var cerr *cloud.Error
	if errors.As(err, &cerr) {
		return &toolError{Code: string(cerr.Code), Message: cerr.Message}
	}
	p := providers[def.provider]
	if ctx.Err() != nil {
		return &toolError{Code: string(p.upstream), Message: "the tool call took longer than 30 seconds"}
	}
	s.cfg.Logger.Error("provider call failed", "tool", def.name, "error", err)
	return &toolError{Code: string(p.upstream), Message: "the " + p.label + " request failed"}
}

type listResult struct {
	Items      any     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type toolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func okResult(v any) *mcp.CallToolResult {
	data, err := json.Marshal(v)
	if err != nil {
		return errorResult(codeInternal, "the result could not be encoded")
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}, StructuredContent: json.RawMessage(data)}
}

func errorResult(code, message string) *mcp.CallToolResult {
	data, _ := json.Marshal(toolError{Code: code, Message: message})
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		StructuredContent: json.RawMessage(data),
	}
}

func auditArguments(raw json.RawMessage) string {
	var compact bytes.Buffer
	text := string(raw)
	if err := json.Compact(&compact, raw); err == nil {
		text = compact.String()
	}
	if len(text) <= maxAuditArgsLength {
		return text
	}
	cut := maxAuditArgsLength
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
