package vaultmcp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/contract"
)

const (
	endpointPath  = "/vault/mcp"
	dialTimeout   = 10 * time.Second
	tlsTimeout    = 10 * time.Second
	headerTimeout = 30 * time.Second
	idleTimeout   = 90 * time.Second
	keepAlive     = 30 * time.Second
	maxToolPages  = 100
)

var (
	errRedirect     = errors.New("서버가 다른 주소로 보내려고 했습니다. 계정의 키를 지키려고 리다이렉트는 따라가지 않습니다")
	errTooManyPages = errors.New("서버 도구 목록의 페이지가 너무 많습니다")
)

// NewHTTPDialer returns the Streamable HTTP RemoteDialer.
func NewHTTPDialer() RemoteDialer {
	return func(ctx context.Context, serverURL, accountKey string) (RemoteSession, error) {
		client := &http.Client{
			Transport: &bearerTransport{key: accountKey, next: newTransport()},
			// Why: a redirect could carry the Bearer key to a host the user never approved in the dialog.
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
		}
		t := &mcp.StreamableClientTransport{
			Endpoint:             strings.TrimSuffix(serverURL, "/") + endpointPath,
			HTTPClient:           client,
			MaxRetries:           -1,
			DisableStandaloneSSE: true,
		}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: implName, Version: implVersion}, nil).Connect(ctx, t, nil)
		if err != nil {
			client.CloseIdleConnections()
			return nil, fmt.Errorf("서버 MCP 연결 실패: %w", err)
		}
		return &httpSession{cs: cs, client: client}, nil
	}
}

// Why: Proxy is nil on purpose; HTTPS_PROXY in the environment could be set by an AI to see the traffic.
func newTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: keepAlive}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   tlsTimeout,
		ResponseHeaderTimeout: headerTimeout,
		IdleConnTimeout:       idleTimeout,
		ForceAttemptHTTP2:     true,
	}
}

type bearerTransport struct {
	key  string
	next http.RoundTripper
}

func (b *bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Header.Set("Authorization", "Bearer "+b.key)
	return b.next.RoundTrip(r2)
}

type httpSession struct {
	cs     *mcp.ClientSession
	client *http.Client
}

func (h *httpSession) ListTools(ctx context.Context) ([]*mcp.Tool, error) {
	var out []*mcp.Tool
	cursor := ""
	for range maxToolPages {
		res, err := h.cs.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, fmt.Errorf("서버 도구 목록 조회 실패: %w", err)
		}
		out = append(out, res.Tools...)
		if res.NextCursor == "" {
			return out, nil
		}
		cursor = res.NextCursor
	}
	return nil, errTooManyPages
}

func (h *httpSession) CallTool(ctx context.Context, name string, args json.RawMessage, secrets map[string]string) (*mcp.CallToolResult, error) {
	params := &mcp.CallToolParams{Name: name, Arguments: arguments(args)}
	if len(secrets) > 0 {
		params.Meta = mcp.Meta{contract.MetaKeyValues: secrets}
	}
	return h.cs.CallTool(ctx, params)
}

func arguments(args json.RawMessage) any {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]any{}
	}
	return json.RawMessage(trimmed)
}

func (h *httpSession) Close() error {
	err := h.cs.Close()
	h.client.CloseIdleConnections()
	return err
}
