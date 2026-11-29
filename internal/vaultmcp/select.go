package vaultmcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	redactedMark      = "[REDACTED]"
	problemMissing    = "missing"
	problemNotAllowed = "not_allowed"
	msgNoResult       = "서버가 결과를 보내지 않았습니다"
	msgNonText        = "서버 결과에 텍스트가 아닌 내용이 있어서 전달하지 않았습니다 (보낸 비밀값을 가릴 수 없습니다)"
	msgKeyCollision   = "서버 결과의 키가 비밀값을 가린 뒤에 서로 같아져서 전달하지 않았습니다"
)

// SecretProblem tells why a required secret cannot be sent.
type SecretProblem struct{ Name, Reason, Hint string }

func selectSecrets(required []string, snap *vault.Snapshot, macKey []byte) (ok []string, problems []SecretProblem) {
	seen := map[string]bool{}
	for _, name := range required {
		if seen[name] {
			continue
		}
		seen[name] = true
		switch {
		case !snap.Has(name):
			problems = append(problems, SecretProblem{
				Name:   name,
				Reason: problemMissing,
				Hint:   fmt.Sprintf("등록되지 않았습니다. 'moadm-vault set %s'로 등록하고 'moadm-vault remote allow %s'로 서버 전송을 허용하십시오", name, name),
			})
		case !snap.RemoteAllowedVerified(name, macKey):
			problems = append(problems, SecretProblem{
				Name:   name,
				Reason: problemNotAllowed,
				Hint:   fmt.Sprintf("서버 전송이 허용되지 않았습니다. 'moadm-vault remote allow %s'를 실행하십시오", name),
			})
		default:
			ok = append(ok, name)
		}
	}
	return ok, problems
}

// Why: the server may echo what it received; the AI must never get back the values or the account key.
func redactResult(res *mcp.CallToolResult, secrets []string) *mcp.CallToolResult {
	if res == nil {
		return toolError(msgNoResult)
	}
	values := redactValues(secrets)
	out := &mcp.CallToolResult{IsError: res.IsError, Content: []mcp.Content{}}
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			return toolError(msgNonText)
		}
		out.Content = append(out.Content, &mcp.TextContent{Text: redactText(tc.Text, values)})
	}
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return toolError(msgNonText)
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return toolError(msgNonText)
		}
		clean, ok := redactJSON(v, values)
		if !ok {
			return toolError(msgKeyCollision)
		}
		out.StructuredContent = clean
	}
	return out
}

func redactValues(secrets []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range secrets {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func redactJSON(v any, values []string) (any, bool) {
	switch x := v.(type) {
	case string:
		return redactText(x, values), true
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			r, ok := redactJSON(e, values)
			if !ok {
				return nil, false
			}
			out[i] = r
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			nk := redactText(k, values)
			if _, dup := out[nk]; dup {
				return nil, false
			}
			r, ok := redactJSON(e, values)
			if !ok {
				return nil, false
			}
			out[nk] = r
		}
		return out, true
	}
	return v, true
}

type span struct{ from, to int }

// Why: every occurrence of every value is merged first, so overlapping values (abc, bcdef) leave no visible part.
func redactText(text string, values []string) string {
	var spans []span
	for _, v := range values {
		if v == "" {
			continue
		}
		for i := 0; i < len(text); {
			j := strings.Index(text[i:], v)
			if j < 0 {
				break
			}
			spans = append(spans, span{i + j, i + j + len(v)})
			i += j + 1
		}
	}
	if len(spans) == 0 {
		return text
	}
	sort.Slice(spans, func(a, b int) bool { return spans[a].from < spans[b].from })
	var b strings.Builder
	last := 0
	cur := spans[0]
	for _, sp := range spans[1:] {
		if sp.from <= cur.to {
			cur.to = max(cur.to, sp.to)
			continue
		}
		b.WriteString(text[last:cur.from])
		b.WriteString(redactedMark)
		last, cur = cur.to, sp
	}
	b.WriteString(text[last:cur.from])
	b.WriteString(redactedMark)
	b.WriteString(text[cur.to:])
	return b.String()
}
