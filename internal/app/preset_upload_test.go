package app_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

func TestPresetAC01_CreateZip_PendingAndNotListed(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	r := e.createPresetResponse(seller, zipFields("Go 리뷰 하네스", 0), makeZip(t, "v1"))
	expectStatus(t, r, http.StatusCreated)
	p := decodeMyPreset(t, r)
	if p.LatestVersion.Status != "pending" {
		t.Errorf("latestVersion.status = %q, want pending", p.LatestVersion.Status)
	}
	if slices.Contains(e.publicIDs(), p.PresetID) {
		t.Errorf("pending preset %s is in the public list", p.PresetID)
	}
}

func TestPresetAC02_CreateGit_StoresZip(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	archive := makeZip(t, "git")
	e.fetcher.respond(archive, nil)

	r := e.createPresetResponse(seller, gitFields("Git 프리셋", "https://github.com/octo/harness"), nil)
	expectStatus(t, r, http.StatusCreated)
	p := decodeMyPreset(t, r)
	if p.LatestVersion.SourceType != "git" || p.LatestVersion.Status != "pending" {
		t.Errorf("latestVersion = %+v, want sourceType git and status pending", p.LatestVersion)
	}
	if got := e.fetcher.sources(); len(got) != 1 || got[0].Owner != "octo" || got[0].Repo != "harness" {
		t.Errorf("fetcher calls = %+v, want one call for octo/harness", got)
	}
	stored := e.do(http.MethodGet, "/v1/admin/preset-versions/"+p.LatestVersion.VersionID+"/download", bearer(admin.Token), nil)
	expectZipBody(t, stored, archive)
}

func TestPresetEC06_InvalidFields(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	file := makeZip(t, "v1")
	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{"title_missing", func(f map[string]string) { delete(f, "title") }},
		{"title_empty", func(f map[string]string) { f["title"] = "" }},
		{"title_101_runes", func(f map[string]string) { f["title"] = strings.Repeat("가", 101) }},
		{"description_missing", func(f map[string]string) { delete(f, "description") }},
		{"description_5001_runes", func(f map[string]string) { f["description"] = strings.Repeat("가", 5001) }},
		{"price_missing", func(f map[string]string) { delete(f, "priceKrw") }},
		{"price_negative", func(f map[string]string) { f["priceKrw"] = "-1" }},
		{"source_type_missing", func(f map[string]string) { delete(f, "sourceType") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := zipFields("프리셋", 1000)
			tc.mutate(fields)
			expectError(t, e.createPresetResponse(seller, fields, file), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
	t.Run("zip_without_file", func(t *testing.T) {
		expectError(t, e.createPresetResponse(seller, zipFields("프리셋", 1000), nil), http.StatusBadRequest, "INVALID_REQUEST")
	})
}

func TestPresetEC07_FileTooLarge(t *testing.T) {
	const limit = 1024
	big := makeStoredZip(t, 2*limit)

	t.Run("zip_upload", func(t *testing.T) {
		e := newEnv(t, withMaxFileBytes(limit))
		seller := e.newAccount()
		expectError(t, e.createPresetResponse(seller, zipFields("큰 파일", 0), big), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		if n := storedFileCount(t, e.storageDir); n != 0 {
			t.Errorf("storage has %d files after the rejected upload, want 0", n)
		}
		if got := e.myPresets(seller); len(got) != 0 {
			t.Errorf("account presets = %d, want 0", len(got))
		}
	})

	t.Run("git_archive", func(t *testing.T) {
		e := newEnv(t, withMaxFileBytes(limit))
		seller := e.newAccount()
		e.fetcher.respond(big, nil)
		expectError(t, e.createPresetResponse(seller, gitFields("큰 저장소", "https://github.com/octo/big"), nil), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		if n := storedFileCount(t, e.storageDir); n != 0 {
			t.Errorf("storage has %d files after the rejected archive, want 0", n)
		}
		if got := e.myPresets(seller); len(got) != 0 {
			t.Errorf("account presets = %d, want 0", len(got))
		}
	})
}

func TestPresetEC08_NotZip(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	cases := map[string][]byte{
		"plain_text": []byte("this is not a zip archive"),
		"png_header": append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...),
	}
	for name, file := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.createPresetResponse(seller, zipFields("프리셋", 0), file), http.StatusUnprocessableEntity, "INVALID_PRESET_FILE")
		})
	}
}

func TestPresetEC09_InvalidRepoURL(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	e.fetcher.respond(makeZip(t, "git"), nil)
	urls := map[string]string{
		"http_scheme":     "http://github.com/octo/harness",
		"other_host":      "https://gitlab.com/octo/harness",
		"host_suffix":     "https://github.com.evil.example/octo/harness",
		"userinfo":        "https://user@github.com/octo/harness",
		"owner_only":      "https://github.com/octo",
		"extra_path":      "https://github.com/octo/harness/tree/main",
		"dot_dot_owner":   "https://github.com/../harness",
		"loopback_ip":     "https://127.0.0.1/octo/harness",
		"query_string":    "https://github.com/octo/harness?x=1",
		"internal_target": "https://169.254.169.254/latest/meta-data",
	}
	for name, u := range urls {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.createPresetResponse(seller, gitFields("Git 프리셋", u), nil), http.StatusUnprocessableEntity, "INVALID_REPOSITORY")
		})
	}
	t.Run("ref_with_dot_dot", func(t *testing.T) {
		fields := gitFields("Git 프리셋", "https://github.com/octo/harness")
		fields["repoRef"] = "../../etc"
		expectError(t, e.createPresetResponse(seller, fields, nil), http.StatusUnprocessableEntity, "INVALID_REPOSITORY")
	})
	if got := e.fetcher.sources(); len(got) != 0 {
		t.Errorf("fetcher was called %d times for invalid input, want 0: %+v", len(got), got)
	}
}

func TestPresetEC10_RepoNotFound(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	e.fetcher.respond(nil, fmt.Errorf("fetch octo/missing: %w", preset.ErrRepositoryNotFound))
	r := e.createPresetResponse(seller, gitFields("없는 저장소", "https://github.com/octo/missing"), nil)
	expectError(t, r, http.StatusUnprocessableEntity, "INVALID_REPOSITORY")
}

func TestPresetEC11_UpstreamFailure(t *testing.T) {
	cases := map[string]error{
		"upstream_error": fmt.Errorf("github status 500: %w", preset.ErrUpstreamFailed),
		"timeout":        fmt.Errorf("github: %w: %w", preset.ErrUpstreamFailed, context.DeadlineExceeded),
	}
	for name, fetchErr := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			seller := e.newAccount()
			e.fetcher.respond(nil, fetchErr)
			r := e.createPresetResponse(seller, gitFields("Git 프리셋", "https://github.com/octo/harness"), nil)
			expectError(t, r, http.StatusBadGateway, "UPSTREAM_ERROR")
			if got := e.myPresets(seller); len(got) != 0 {
				t.Errorf("account presets = %d after the upstream failure, want 0", len(got))
			}
			if n := storedFileCount(t, e.storageDir); n != 0 {
				t.Errorf("storage has %d files after the upstream failure, want 0", n)
			}
		})
	}
}

func TestPresetEC12_AIKitUnsupported(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	fields := zipFields("AI 킷", 0)
	fields["sourceType"] = "ai_kit"
	expectError(t, e.createPresetResponse(seller, fields, makeZip(t, "v1")), http.StatusUnprocessableEntity, "UNSUPPORTED_SOURCE_TYPE")
}
