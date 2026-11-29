package mcpapi

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	diagToolName     = "vault_check"
	diagRequiredName = "MOADM_DIAG_SECRET"
	diagMissing      = "MOADM_DIAG_SECRET을 받지 못했습니다. PC에서 'moadm-vault set MOADM_DIAG_SECRET'과 'moadm-vault remote allow MOADM_DIAG_SECRET'을 실행하십시오"
)

// DiagTool returns the vault_check diagnostic tool.
func DiagTool() ToolSpec {
	return ToolSpec{
		Tool: &mcp.Tool{
			Name:        diagToolName,
			Description: "moadm-vault가 보낸 비밀값의 이름을 확인합니다. 값은 반환하지 않습니다.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		RequiredSecrets: []string{diagRequiredName},
		Handler:         diagHandler,
	}
}

func diagHandler(_ context.Context, _ *mcp.CallToolRequest, secrets map[string]string) (*mcp.CallToolResult, error) {
	names := sortedKeys(secrets)
	if len(names) == 0 {
		return toolError(diagMissing), nil
	}
	out := map[string]any{"receivedSecretNames": names}
	b, err := json.Marshal(out)
	if err != nil {
		return toolError(nilMessage), nil
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: out,
	}, nil
}
