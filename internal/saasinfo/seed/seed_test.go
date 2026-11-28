package seed_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/seed"
)

var fixedNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func validReview(url string) map[string]any {
	return map[string]any{
		"source_type":  "community_global",
		"source_name":  "Reddit r/aws",
		"url":          url,
		"title":        "AWS bill shock",
		"excerpt":      "요금이 예상보다 많이 나왔다는 후기",
		"sentiment":    "negative",
		"topics":       []any{"pricing", "billing-alerts"},
		"published_at": "2025-03-01",
		"verified_at":  "2026-11-28",
	}
}

func validProvider(id string) map[string]any {
	return map[string]any{
		"id":                 id,
		"name":               "Amazon Web Services",
		"category":           "iaas",
		"summary":            "대표 IaaS",
		"website":            "https://aws.amazon.com",
		"pricing_summary":    "사용량 과금",
		"free_tier":          "12개월 프리티어",
		"pricing_as_of":      "2026-11-01",
		"pricing_source_url": "https://aws.amazon.com/pricing",
		"korea_region":       "서울 리전",
		"pros":               []any{"서비스가 많다"},
		"cons":               []any{"요금 구조가 복잡하다"},
		"features":           []any{"EC2", "S3"},
		"reviews": []any{
			validReview("https://reddit.com/r/aws/comments/1"),
			validReview("https://news.ycombinator.com/item?id=2"),
		},
	}
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return b
}

func mapFS(files map[string][]byte) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, data := range files {
		fsys[seed.Dir+"/"+name] = &fstest.MapFile{Data: data}
	}
	return fsys
}

func firstReview(p map[string]any) map[string]any {
	return p["reviews"].([]any)[0].(map[string]any)
}

func TestLoad_EC07_InvalidSeedFailsWithFileName(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		mutate func(p map[string]any)
		raw    func(b []byte) []byte
	}{
		{name: "file name differs from id", file: "gcp.json"},
		{name: "id format", file: "AWS.json", mutate: func(p map[string]any) { p["id"] = "AWS" }},
		{name: "unknown field", mutate: func(p map[string]any) { p["extra"] = 1 }},
		{name: "invalid utf-8", mutate: func(p map[string]any) { p["summary"] = "UTF8MARK" }, raw: func(b []byte) []byte {
			return []byte(strings.Replace(string(b), "UTF8MARK", "\xff\xfe", 1))
		}},
		{name: "category enum", mutate: func(p map[string]any) { p["category"] = "foo" }},
		{name: "empty name", mutate: func(p map[string]any) { p["name"] = "" }},
		{name: "empty summary", mutate: func(p map[string]any) { p["summary"] = "" }},
		{name: "website not https", mutate: func(p map[string]any) { p["website"] = "http://aws.amazon.com" }},
		{name: "pricing_source_url not https", mutate: func(p map[string]any) { p["pricing_source_url"] = "http://aws.amazon.com/pricing" }},
		{name: "pricing_as_of format", mutate: func(p map[string]any) { p["pricing_as_of"] = "2026/11/01" }},
		{name: "empty pro", mutate: func(p map[string]any) { p["pros"] = []any{""} }},
		{name: "duplicate feature", mutate: func(p map[string]any) { p["features"] = []any{"EC2", "EC2"} }},
		{name: "source_type enum", mutate: func(p map[string]any) { firstReview(p)["source_type"] = "foo" }},
		{name: "sentiment enum", mutate: func(p map[string]any) { firstReview(p)["sentiment"] = "great" }},
		{name: "url not https", mutate: func(p map[string]any) { firstReview(p)["url"] = "http://reddit.com/r/aws/comments/1" }},
		{name: "url without host", mutate: func(p map[string]any) { firstReview(p)["url"] = "https:///r/aws" }},
		{name: "duplicate url after normalization", mutate: func(p map[string]any) {
			p["reviews"].([]any)[1].(map[string]any)["url"] = "https://Reddit.com/r/aws/comments/1/#top"
		}},
		{name: "title over 200 runes", mutate: func(p map[string]any) { firstReview(p)["title"] = strings.Repeat("가", 201) }},
		{name: "source_name over 100 runes", mutate: func(p map[string]any) { firstReview(p)["source_name"] = strings.Repeat("가", 101) }},
		{name: "empty excerpt", mutate: func(p map[string]any) { firstReview(p)["excerpt"] = "" }},
		{name: "excerpt over 300 runes", mutate: func(p map[string]any) { firstReview(p)["excerpt"] = strings.Repeat("가", 301) }},
		{name: "published_at format", mutate: func(p map[string]any) { firstReview(p)["published_at"] = "2025-3-1" }},
		{name: "published_at after verified_at", mutate: func(p map[string]any) {
			firstReview(p)["published_at"] = "2026-11-28"
			firstReview(p)["verified_at"] = "2026-11-27"
		}},
		{name: "verified_at after today plus one day", mutate: func(p map[string]any) { firstReview(p)["verified_at"] = "2026-12-01" }},
		{name: "empty topics", mutate: func(p map[string]any) { firstReview(p)["topics"] = []any{} }},
		{name: "topic not lowercase", mutate: func(p map[string]any) { firstReview(p)["topics"] = []any{"Pricing"} }},
		{name: "topic not kebab-case", mutate: func(p map[string]any) { firstReview(p)["topics"] = []any{"cold start"} }},
		{name: "duplicate topic", mutate: func(p map[string]any) { firstReview(p)["topics"] = []any{"pricing", "pricing"} }},
		{name: "control character", mutate: func(p map[string]any) { firstReview(p)["excerpt"] = "요약\u0007" }},
		{name: "bidi override", mutate: func(p map[string]any) { firstReview(p)["title"] = "abc\u202edef" }},
		{name: "zero-width character", mutate: func(p map[string]any) { p["summary"] = "대표\u200bIaaS" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := validProvider("aws")
			if tc.mutate != nil {
				tc.mutate(p)
			}
			data := encode(t, p)
			if tc.raw != nil {
				data = tc.raw(data)
			}
			file := tc.file
			if file == "" {
				file = "aws.json"
			}
			_, err := seed.Load(mapFS(map[string][]byte{file: data}), fixedNow)
			if err == nil {
				t.Fatal("Load error = nil, want validation error")
			}
			if !strings.Contains(err.Error(), file) {
				t.Errorf("error %q does not contain file name %q", err.Error(), file)
			}
		})
	}
}

func TestLoad_EC07_NoSeedFiles(t *testing.T) {
	_, err := seed.Load(fstest.MapFS{}, fixedNow)
	if err == nil {
		t.Fatal("Load error = nil, want error for empty seed directory")
	}
}

func TestLoad_EC07_ValidSeed(t *testing.T) {
	t.Run("sorted by file name with review provider id", func(t *testing.T) {
		gcp := validProvider("gcp")
		gcp["name"] = "Google Cloud"
		fsys := mapFS(map[string][]byte{
			"gcp.json": encode(t, gcp),
			"aws.json": encode(t, validProvider("aws")),
		})
		got, err := seed.Load(fsys, fixedNow)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(got) != 2 || got[0].ID != "aws" || got[1].ID != "gcp" {
			t.Fatalf("providers = %v, want [aws gcp]", providerIDs(got))
		}
		if len(got[0].Reviews) != 2 || got[0].Reviews[0].ProviderID != "aws" {
			t.Errorf("aws reviews = %+v, want 2 reviews with provider id aws", got[0].Reviews)
		}
	})

	t.Run("utf-8 bom is stripped", func(t *testing.T) {
		data := append([]byte("\xef\xbb\xbf"), encode(t, validProvider("aws"))...)
		if _, err := seed.Load(mapFS(map[string][]byte{"aws.json": data}), fixedNow); err != nil {
			t.Fatalf("Load: %v", err)
		}
	})

	t.Run("verified_at today plus one day is allowed", func(t *testing.T) {
		p := validProvider("aws")
		firstReview(p)["verified_at"] = "2026-11-30"
		if _, err := seed.Load(mapFS(map[string][]byte{"aws.json": encode(t, p)}), fixedNow); err != nil {
			t.Fatalf("Load: %v", err)
		}
	})

	t.Run("text is normalized to NFC", func(t *testing.T) {
		p := validProvider("aws")
		p["summary"] = "한"
		got, err := seed.Load(mapFS(map[string][]byte{"aws.json": encode(t, p)}), fixedNow)
		if err != nil || len(got) != 1 {
			t.Fatalf("Load = %d providers, %v; want 1", len(got), err)
		}
		if got[0].Summary != "한" {
			t.Errorf("summary = %q, want NFC %q", got[0].Summary, "한")
		}
	})

	t.Run("normalized url is stored", func(t *testing.T) {
		p := validProvider("aws")
		firstReview(p)["url"] = "https://Reddit.COM/r/aws/comments/1/?utm_source=x&b=2#frag"
		got, err := seed.Load(mapFS(map[string][]byte{"aws.json": encode(t, p)}), fixedNow)
		if err != nil || len(got) != 1 || len(got[0].Reviews) == 0 {
			t.Fatalf("Load = %d providers, %v; want 1 with reviews", len(got), err)
		}
		if want := "https://reddit.com/r/aws/comments/1?b=2"; got[0].Reviews[0].URL != want {
			t.Errorf("url = %q, want %q", got[0].Reviews[0].URL, want)
		}
	})
}

func providerIDs(ps []saasinfo.Provider) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func TestNormalizeURL_EC07(t *testing.T) {
	cases := map[string]string{
		"https://Reddit.COM/r/x/":                        "https://reddit.com/r/x",
		"HTTPS://a.com/p":                                "https://a.com/p",
		"https://a.com/p#frag":                           "https://a.com/p",
		"https://a.com/p?utm_source=x":                   "https://a.com/p",
		"https://a.com/p?utm_source=x&utm_medium=y&id=3": "https://a.com/p?id=3",
		"https://a.com/Path/Case":                        "https://a.com/Path/Case",
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			got, err := seed.NormalizeURL(in)
			if err != nil {
				t.Fatalf("NormalizeURL: %v", err)
			}
			if got != want {
				t.Errorf("NormalizeURL(%q) = %q, want %q", in, got, want)
			}
		})
	}
}
