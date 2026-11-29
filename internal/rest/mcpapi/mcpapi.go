package mcpapi

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/contract"
)

const (
	maxBodyBytes  = 64 << 10
	serverName    = "moadm"
	serverVersion = "0.1.0"
	methodCall    = "tools/call"
	panicMessage  = "도구를 실행하는 중에 서버 내부 오류가 발생했습니다"
	nilMessage    = "도구가 결과를 반환하지 않았습니다"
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
	log := c.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// Why: the SDK logger is left unset because SDK messages may quote request params, which carry secret values.
	server := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: serverVersion}, nil)
	required := make(map[string][]string, len(c.Tools))
	for i, spec := range c.Tools {
		if spec.Tool == nil || spec.Handler == nil {
			panic(fmt.Sprintf("mcpapi: tool %d has no Tool or Handler", i))
		}
		names := append([]string{}, spec.RequiredSecrets...)
		tool := *spec.Tool
		tool.Meta = maps.Clone(spec.Tool.Meta)
		if tool.Meta == nil {
			tool.Meta = mcp.Meta{}
		}
		tool.Meta[contract.MetaKeyRequired] = names
		required[tool.Name] = names
		server.AddTool(&tool, toolHandler(tool.Name, spec.Handler, log))
	}
	server.AddReceivingMiddleware(receiveSecrets(required))

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: maxBodyBytes,
		// [Assumption] /mcp sits behind the account-key check, which a DNS-rebinding page cannot pass;
		// without this a same-host reverse proxy would get 403 for every request.
		DisableLocalhostProtection: true,
	})
	return noStore(h)
}

type secretsKey struct{}

// Why: the values leave params._meta before any other handler sees the request; only the tool handler gets them.
func receiveSecrets(required map[string][]string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if method != methodCall || !ok || call.Params == nil {
				return next(ctx, method, req)
			}
			raw := call.Params.Meta[contract.MetaKeyValues]
			delete(call.Params.Meta, contract.MetaKeyValues)
			secrets := pickSecrets(required[call.Params.Name], raw)
			return next(context.WithValue(ctx, secretsKey{}, secrets), method, req)
		}
	}
}

func pickSecrets(declared []string, raw any) map[string]string {
	out := map[string]string{}
	values, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	for _, name := range declared {
		if v, ok := values[name].(string); ok && contract.ValidValue(v) {
			out[name] = v
		}
	}
	return out
}

func secretsFrom(ctx context.Context) map[string]string {
	if s, ok := ctx.Value(secretsKey{}).(map[string]string); ok {
		return s
	}
	return map[string]string{}
}

func toolHandler(name string, h func(context.Context, *mcp.CallToolRequest, map[string]string) (*mcp.CallToolResult, error), log *slog.Logger) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (res *mcp.CallToolResult, err error) {
		secrets := secretsFrom(ctx)
		log.LogAttrs(ctx, slog.LevelDebug, "mcp tool call", slog.String("tool", name), slog.Any("secretNames", sortedKeys(secrets)))
		// Why: a panic here runs on an SDK goroutine that the HTTP Recover middleware never sees; its value may hold a secret.
		defer func() {
			if v := recover(); v != nil {
				log.LogAttrs(ctx, slog.LevelError, "mcp tool panic", slog.String("tool", name))
				res, err = toolError(panicMessage), nil
			}
		}()
		res, err = h(ctx, req, secrets)
		if res == nil && err == nil {
			res = toolError(nilMessage)
		}
		return res, err
	}
}

func toolError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Why: the SDK sets "Cache-Control: no-cache" on its responses, which would replace the router's no-store.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&noStoreWriter{ResponseWriter: w}, r)
	})
}

type noStoreWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *noStoreWriter) setHeader() {
	if !w.wrote {
		w.wrote = true
		w.Header().Set("Cache-Control", "no-store")
	}
}

func (w *noStoreWriter) WriteHeader(status int) {
	w.setHeader()
	w.ResponseWriter.WriteHeader(status)
}

func (w *noStoreWriter) Write(b []byte) (int, error) {
	w.setHeader()
	return w.ResponseWriter.Write(b)
}

func (w *noStoreWriter) FlushError() error {
	w.setHeader()
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *noStoreWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
