package mcptool_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/mcptool"
)

type fakeRepo struct {
	providers []saasinfo.Provider
	err       error
}

func (f *fakeRepo) List(_ context.Context, category saasinfo.Category) ([]saasinfo.Provider, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []saasinfo.Provider
	for _, p := range f.providers {
		if category == "" || p.Category == category {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (saasinfo.Provider, error) {
	if f.err != nil {
		return saasinfo.Provider{}, f.err
	}
	for _, p := range f.providers {
		if p.ID == id {
			return p, nil
		}
	}
	return saasinfo.Provider{}, saasinfo.ErrNotFound
}

func (f *fakeRepo) GetMany(_ context.Context, ids []string) ([]saasinfo.Provider, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []saasinfo.Provider
	for _, p := range f.providers {
		for _, id := range ids {
			if p.ID == id {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

func (f *fakeRepo) Search(_ context.Context, _ saasinfo.ReviewFilter) ([]saasinfo.Review, error) {
	return nil, f.err
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func connect(t *testing.T, repo saasinfo.Repository) (*mcp.ClientSession, *syncBuffer) {
	t.Helper()
	ctx := context.Background()
	logs := &syncBuffer{}
	srv := mcptool.NewServer(saasinfo.NewService(repo), slog.New(slog.NewTextHandler(logs, nil)))
	if srv == nil {
		t.Fatal("mcptool.NewServer returned nil")
	}
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, logs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return res
}

func structured(t *testing.T, res *mcp.CallToolResult) map[string]json.RawMessage {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", resultText(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("structured content %s is not an object: %v", raw, err)
	}
	return out
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func TestTools_AC02_ListsFourToolsWithSchemas(t *testing.T) {
	cs, _ := connect(t, &fakeRepo{})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	required := map[string][]string{}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.InputSchema == nil {
			t.Errorf("tool %s has no input schema", tool.Name)
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("schema of %s: %v", tool.Name, err)
		}
		sort.Strings(schema.Required)
		required[tool.Name] = schema.Required
	}
	sort.Strings(names)
	if want := []string{"compare_providers", "get_provider", "list_providers", "search_reviews"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	wantRequired := map[string][]string{
		"list_providers":    nil,
		"get_provider":      {"id"},
		"compare_providers": {"ids"},
		"search_reviews":    {"query"},
	}
	for name, want := range wantRequired {
		if got := required[name]; len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("%s required = %v, want %v", name, got, want)
		}
	}
}

func TestTools_EC15_SchemaViolationIsProtocolError(t *testing.T) {
	cs, _ := connect(t, &fakeRepo{})
	cases := map[string]map[string]any{
		"limit as string": {"query": "pricing", "limit": "10"},
		"query missing":   {"limit": 5},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "search_reviews", Arguments: args})
			if err == nil {
				t.Fatalf("CallTool error = nil (isError=%v), want JSON-RPC protocol error", res != nil && res.IsError)
			}
			var wire *jsonrpc.Error
			if !errors.As(err, &wire) || wire.Code != jsonrpc.CodeInvalidParams {
				t.Errorf("error = %v, want JSON-RPC code %d", err, jsonrpc.CodeInvalidParams)
			}
		})
	}
}

func TestTools_EC16_InternalErrorHidesDetails(t *testing.T) {
	cs, logs := connect(t, &fakeRepo{err: errors.New("SQL logic error: no such table: providers (SELECT id FROM providers)")})
	res := callTool(t, cs, "list_providers", map[string]any{})
	if !res.IsError {
		t.Fatal("IsError = false, want tool error")
	}
	text := resultText(res)
	if text != "internal error" {
		t.Errorf("text = %q, want %q", text, "internal error")
	}
	if !strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("logs = %q, want an ERROR entry", logs.String())
	}
}

func TestTools_ResponseSlicesAreArraysNotNull(t *testing.T) {
	repo := &fakeRepo{providers: []saasinfo.Provider{
		{ID: "aws", Name: "AWS", Category: saasinfo.CategoryIaaS},
		{ID: "gcp", Name: "GCP", Category: saasinfo.CategoryIaaS, Reviews: []saasinfo.Review{{
			ProviderID: "gcp", SourceType: saasinfo.SourceBlog, SourceName: "blog", URL: "https://blog.example.org/a",
			Title: "t", Excerpt: "요약", Sentiment: saasinfo.SentimentMixed, PublishedAt: "2025-01-01", VerifiedAt: "2026-11-28",
		}}},
	}}
	cs, _ := connect(t, repo)

	t.Run("list_providers empty", func(t *testing.T) {
		out := structured(t, callTool(t, cs, "list_providers", map[string]any{"category": "baas"}))
		if string(out["providers"]) != "[]" {
			t.Errorf("providers = %s, want []", out["providers"])
		}
	})
	t.Run("get_provider nil slices", func(t *testing.T) {
		out := structured(t, callTool(t, cs, "get_provider", map[string]any{"id": "aws"}))
		for _, field := range []string{"pros", "cons", "features", "reviews"} {
			if string(out[field]) != "[]" {
				t.Errorf("%s = %s, want []", field, out[field])
			}
		}
	})
	t.Run("review topics nil", func(t *testing.T) {
		out := structured(t, callTool(t, cs, "get_provider", map[string]any{"id": "gcp"}))
		var reviews []map[string]json.RawMessage
		if err := json.Unmarshal(out["reviews"], &reviews); err != nil || len(reviews) != 1 {
			t.Fatalf("reviews = %s, %v", out["reviews"], err)
		}
		if string(reviews[0]["topics"]) != "[]" {
			t.Errorf("topics = %s, want []", reviews[0]["topics"])
		}
	})
	t.Run("compare zero sentiment", func(t *testing.T) {
		out := structured(t, callTool(t, cs, "compare_providers", map[string]any{"ids": []string{"aws", "gcp"}}))
		var providers []map[string]json.RawMessage
		if err := json.Unmarshal(out["providers"], &providers); err != nil || len(providers) != 2 {
			t.Fatalf("providers = %s, %v", out["providers"], err)
		}
		if string(providers[0]["pros"]) != "[]" {
			t.Errorf("aws pros = %s, want []", providers[0]["pros"])
		}
		var sentiment map[string]int
		if err := json.Unmarshal(providers[0]["sentiment"], &sentiment); err != nil {
			t.Fatalf("sentiment = %s: %v", providers[0]["sentiment"], err)
		}
		if want := map[string]int{"positive": 0, "negative": 0, "mixed": 0}; !reflect.DeepEqual(sentiment, want) {
			t.Errorf("sentiment = %v, want %v", sentiment, want)
		}
	})
	t.Run("search_reviews empty", func(t *testing.T) {
		out := structured(t, callTool(t, cs, "search_reviews", map[string]any{"query": "zzz"}))
		if string(out["reviews"]) != "[]" || string(out["total"]) != "0" || string(out["truncated"]) != "false" {
			t.Errorf("reviews=%s total=%s truncated=%s, want [] 0 false", out["reviews"], out["total"], out["truncated"])
		}
	})
}
