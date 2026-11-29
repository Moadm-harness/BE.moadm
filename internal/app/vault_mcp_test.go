package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const (
	mcpDiagSecret = "MOADM_DIAG_SECRET"
	// mcpAccept is what a stateless Streamable HTTP POST must accept (SDK streamable.go serveStateless).
	mcpAccept = "application/json, text/event-stream"
)

// accountKey gets a real account key through signup, login, kit save and connection.
func (e *testEnv) accountKey() (account, string) {
	e.t.Helper()
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	return acc, e.connect(acc, k.KitID).AccountKey
}

// postMCP sends one JSON-RPC message to POST /mcp, without initialize, as a stateless client may.
func (e *testEnv) postMCP(auth string, body string) *response {
	return e.do(http.MethodPost, "/vault/mcp", auth, body, "Accept", mcpAccept)
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *testEnv) rpcResult(r *response) json.RawMessage {
	e.t.Helper()
	expectStatus(e.t, r, http.StatusOK)
	var rpc rpcResponse
	r.decode(e.t, &rpc)
	if rpc.Error != nil || len(rpc.Result) == 0 {
		e.t.Fatalf("JSON-RPC response has no result: %s", r)
	}
	return rpc.Result
}

func toolsCallBody(id int, tool string, secrets map[string]string) string {
	params := map[string]any{"name": tool, "arguments": map[string]any{}}
	if secrets != nil {
		params["_meta"] = map[string]any{"moadm/secrets": secrets}
	}
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": params})
	if err != nil {
		panic(err)
	}
	return string(b)
}

const toolsListBody = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`

func TestAC14_MCP_ToolsListWithAccountKey(t *testing.T) {
	e := newEnv(t)
	_, key := e.accountKey()

	var list struct {
		Tools []struct {
			Name string         `json:"name"`
			Meta map[string]any `json:"_meta"`
		} `json:"tools"`
	}
	r := e.postMCP(bearer(key), toolsListBody)
	if err := json.Unmarshal(e.rpcResult(r), &list); err != nil {
		t.Fatalf("decode tools/list result: %v", err)
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if cc := r.Header.Get("Cache-Control"); !headerHasToken(cc, "no-store") {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	for _, tool := range list.Tools {
		if tool.Name != "vault_check" {
			continue
		}
		raw, _ := json.Marshal(tool.Meta["moadm/requiredSecrets"])
		var names []string
		if err := json.Unmarshal(raw, &names); err != nil || len(names) != 1 || names[0] != mcpDiagSecret {
			t.Fatalf("moadm/requiredSecrets = %s, want [%q]", raw, mcpDiagSecret)
		}
		return
	}
	t.Fatalf("tools/list has no vault_check: %+v", list.Tools)
}

func TestEC18_MCP_MissingOrWrongKey_401(t *testing.T) {
	e := newEnv(t)
	acc, _ := e.accountKey()
	body := toolsCallBody(2, "vault_check", map[string]string{mcpDiagSecret: "ec18-value"})

	cases := []struct{ name, auth string }{
		{"no_header", ""},
		{"wrong_key", "Bearer mk_" + strings.Repeat("A", 43)},
		{"jwt_as_bearer", bearer(acc.Token)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.postMCP(tc.auth, body), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
		})
	}
}

func TestAC13_MCP_VaultCheckThroughApp(t *testing.T) {
	const value = "app-diag-VALUE-SHOULD-NOT-RETURN"
	e := newEnv(t)
	_, key := e.accountKey()

	r := e.postMCP(bearer(key), toolsCallBody(3, "vault_check", map[string]string{mcpDiagSecret: value}))
	result := e.rpcResult(r)
	if strings.Contains(string(r.Body), value) {
		t.Fatal("vault_check response contains the secret value")
	}
	var call struct {
		IsError           bool `json:"isError"`
		StructuredContent *struct {
			ReceivedSecretNames []string `json:"receivedSecretNames"`
		} `json:"structuredContent"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(result, &call); err != nil {
		t.Fatalf("decode tools/call result: %v", err)
	}
	if call.IsError {
		t.Fatalf("vault_check returned a tool error: %s", result)
	}
	var names []string
	if call.StructuredContent != nil {
		names = call.StructuredContent.ReceivedSecretNames
	} else if len(call.Content) > 0 {
		var out struct {
			ReceivedSecretNames []string `json:"receivedSecretNames"`
		}
		_ = json.Unmarshal([]byte(call.Content[0].Text), &out)
		names = out.ReceivedSecretNames
	}
	if len(names) != 1 || names[0] != mcpDiagSecret {
		t.Fatalf("receivedSecretNames = %v, want [%s]; result = %s", names, mcpDiagSecret, result)
	}
}

func TestAPI01_MCP_BodyOver64KiB_413(t *testing.T) {
	e := newEnv(t)
	_, key := e.accountKey()
	body := `{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"pad":"` + strings.Repeat("a", 70<<10) + `"}}}`

	expectStatus(t, e.postMCP(bearer(key), body), http.StatusRequestEntityTooLarge)
}
