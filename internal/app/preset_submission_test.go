package app_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
)

type formPart struct {
	name     string
	filename string
	body     []byte
}

func textPart(name, value string) formPart { return formPart{name: name, body: []byte(value)} }

func filePart(body []byte) formPart {
	return formPart{name: "file", filename: "preset.zip", body: body}
}

func zipParts(title string, file []byte) []formPart {
	return []formPart{
		textPart("title", title),
		textPart("description", "설명"),
		textPart("priceKrw", "0"),
		textPart("sourceType", "zip"),
		filePart(file),
	}
}

func multipartBody(parts []formPart) ([]byte, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		var pw io.Writer
		var err error
		if p.filename != "" {
			pw, err = w.CreateFormFile(p.name, p.filename)
		} else {
			pw, err = w.CreateFormField(p.name)
		}
		if err != nil {
			panic(err)
		}
		if _, err := pw.Write(p.body); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}

func (e *testEnv) postRaw(path, auth, contentType string, body []byte) *response {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return &response{Code: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

func (e *testEnv) postParts(path string, acc account, parts ...formPart) *response {
	body, ct := multipartBody(parts)
	return e.postRaw(path, bearer(acc.Token), ct, body)
}

// rebuild makes a new handler on the same DB and storage folder after the test changes e.opts.
func (e *testEnv) rebuild() {
	e.t.Helper()
	e.h = app.NewHandler(e.cfg, e.db, e.opts)
}

func expectNoStoredFiles(t *testing.T, e *testEnv) {
	t.Helper()
	if n := storedFileCount(t, e.storageDir); n != 0 {
		t.Errorf("storage has %d files, want 0", n)
	}
}

func TestPresetUpload_RejectedBodiesLeaveNoFile(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	file := makeZip(t, "v1")
	full, ct := multipartBody(zipParts("프리셋", file))
	eleven := zipParts("프리셋", file)
	for i := range 6 {
		eleven = append(eleven, textPart(fmt.Sprintf("extra%d", i), "x"))
	}
	cases := []struct {
		name   string
		send   func() *response
		status int
		code   string
	}{
		{"json_body", func() *response {
			return e.do(http.MethodPost, "/v1/presets", bearer(seller.Token), map[string]string{"title": "x"})
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"duplicate_field", func() *response {
			return e.postParts("/v1/presets", seller, append(zipParts("프리셋", file), textPart("title", "또"))...)
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"two_files", func() *response {
			return e.postParts("/v1/presets", seller, append(zipParts("프리셋", file), filePart(file))...)
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"eleven_parts", func() *response {
			return e.postParts("/v1/presets", seller, eleven...)
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"text_part_over_64KB", func() *response {
			return e.postParts("/v1/presets", seller, append(zipParts("프리셋", file), textPart("note", strings.Repeat("a", 64<<10+1)))...)
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"file_first_then_bad_title", func() *response {
			return e.postParts("/v1/presets", seller, filePart(file), textPart("description", "d"), textPart("priceKrw", "0"), textPart("sourceType", "zip"))
		}, http.StatusBadRequest, "INVALID_REQUEST"},
		{"file_with_unknown_source_type", func() *response {
			return e.postParts("/v1/presets", seller, filePart(file), textPart("title", "t"), textPart("description", "d"), textPart("priceKrw", "0"), textPart("sourceType", "ai_kit"))
		}, http.StatusUnprocessableEntity, "UNSUPPORTED_SOURCE_TYPE"},
		{"file_with_bad_repo_url", func() *response {
			return e.postParts("/v1/presets", seller, filePart(file), textPart("title", "t"), textPart("description", "d"), textPart("priceKrw", "0"),
				textPart("sourceType", "git"), textPart("repoUrl", "https://gitlab.com/a/b"))
		}, http.StatusUnprocessableEntity, "INVALID_REPOSITORY"},
		{"not_a_zip", func() *response {
			return e.postParts("/v1/presets", seller, zipParts("프리셋", []byte("plain text, not a zip"))...)
		}, http.StatusUnprocessableEntity, "INVALID_PRESET_FILE"},
		{"truncated_body", func() *response {
			return e.postRaw("/v1/presets", bearer(seller.Token), ct, full[:len(full)-40])
		}, http.StatusBadRequest, "INVALID_REQUEST"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, tc.send(), tc.status, tc.code)
			expectNoStoredFiles(t, e)
		})
	}
	if got := e.myPresets(seller); len(got) != 0 {
		t.Errorf("account presets = %d, want 0", len(got))
	}
}

func TestPresetUpload_PriceFormat(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	file := makeZip(t, "v1")
	for _, price := range []string{"+1", " 1", "1 ", "1e3", "1.0", "0x10", "100000001", "1234567890", "", "１"} {
		t.Run(fmt.Sprintf("%q", price), func(t *testing.T) {
			fields := zipFields("프리셋", 0)
			fields["priceKrw"] = price
			expectError(t, e.createPresetResponse(seller, fields, file), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
	t.Run("max_price", func(t *testing.T) {
		fields := zipFields("프리셋", 0)
		fields["priceKrw"] = "100000000"
		r := e.createPresetResponse(seller, fields, file)
		expectStatus(t, r, http.StatusCreated)
		if p := decodeMyPreset(t, r); p.PriceKrw != 100000000 {
			t.Errorf("priceKrw = %d, want 100000000", p.PriceKrw)
		}
	})
}

func TestPresetUpload_TitleAndDescriptionBoundaries(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	file := makeZip(t, "v1")
	t.Run("max_runes_trimmed", func(t *testing.T) {
		fields := zipFields("", 0)
		fields["title"] = "  " + strings.Repeat("가", 100) + "  "
		fields["description"] = strings.Repeat("나", 5000)
		r := e.createPresetResponse(seller, fields, file)
		expectStatus(t, r, http.StatusCreated)
		if p := decodeMyPreset(t, r); p.Title != strings.Repeat("가", 100) {
			t.Errorf("title = %q, want the trimmed 100 runes", p.Title)
		}
	})
	for name, mutate := range map[string]func(map[string]string){
		"blank_title":         func(f map[string]string) { f["title"] = "   " },
		"blank_description":   func(f map[string]string) { f["description"] = "\t\n" },
		"invalid_utf8_title":  func(f map[string]string) { f["title"] = "\xff\xfe" },
		"empty_source_type":   func(f map[string]string) { f["sourceType"] = "" },
		"git_without_repoUrl": func(f map[string]string) { f["sourceType"] = "git" },
	} {
		t.Run(name, func(t *testing.T) {
			fields := zipFields("프리셋", 0)
			mutate(fields)
			expectError(t, e.createPresetResponse(seller, fields, file), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
}

func TestPresetUpload_GitIgnoresUploadedFile(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	archive := makeZip(t, "git")
	e.fetcher.respond(archive, nil)
	fields := gitFields("Git 프리셋", "https://github.com/octo/harness.git")
	fields["repoRef"] = "v1.0"
	r := e.createPresetResponse(seller, fields, makeZip(t, "ignored upload"))
	expectStatus(t, r, http.StatusCreated)
	p := decodeMyPreset(t, r)
	if n := storedFileCount(t, e.storageDir); n != 1 {
		t.Errorf("storage has %d files, want only the fetched archive", n)
	}
	if got := e.fetcher.sources(); len(got) != 1 || got[0] != (preset.RepoSource{Owner: "octo", Repo: "harness", Ref: "v1.0"}) {
		t.Errorf("fetcher calls = %+v", got)
	}
	expectZipBody(t, e.do(http.MethodGet, "/v1/admin/preset-versions/"+p.LatestVersion.VersionID+"/download", bearer(admin.Token), nil), archive)

	list := e.do(http.MethodGet, "/v1/admin/preset-versions", bearer(admin.Token), nil)
	expectStatus(t, list, http.StatusOK)
	var body struct {
		Versions []struct {
			RepoURL  *string `json:"repoUrl"`
			RepoRef  *string `json:"repoRef"`
			FileSize int64   `json:"fileSize"`
			SHA256   string  `json:"sha256"`
		} `json:"versions"`
	}
	list.decode(t, &body)
	if len(body.Versions) != 1 || body.Versions[0].RepoURL == nil || *body.Versions[0].RepoURL != "https://github.com/octo/harness" ||
		body.Versions[0].RepoRef == nil || *body.Versions[0].RepoRef != "v1.0" || body.Versions[0].FileSize != int64(len(archive)) || len(body.Versions[0].SHA256) != 64 {
		t.Errorf("review list = %s", list.Body)
	}
}

func TestPresetUpload_GitArchiveSizeBoundary(t *testing.T) {
	archive := makeStoredZip(t, 2000)
	t.Run("exactly_at_limit", func(t *testing.T) {
		e := newEnv(t, withMaxFileBytes(int64(len(archive))))
		seller := e.newAccount()
		e.fetcher.respond(archive, nil)
		expectStatus(t, e.createPresetResponse(seller, gitFields("경계", "https://github.com/octo/edge"), nil), http.StatusCreated)
	})
	t.Run("one_byte_over", func(t *testing.T) {
		e := newEnv(t, withMaxFileBytes(int64(len(archive)-1)))
		seller := e.newAccount()
		e.fetcher.respond(archive, nil)
		expectError(t, e.createPresetResponse(seller, gitFields("경계", "https://github.com/octo/edge"), nil), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		expectNoStoredFiles(t, e)
	})
	t.Run("upload_exactly_at_limit", func(t *testing.T) {
		e := newEnv(t, withMaxFileBytes(int64(len(archive))))
		seller := e.newAccount()
		expectStatus(t, e.createPresetResponse(seller, zipFields("경계", 0), archive), http.StatusCreated)
	})
}

func TestPresetUpload_ServiceBusyWhenArchiveSlotsAreTaken(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	limiter := hash.NewLimiter(1)
	e.opts.ArchiveLimiter, e.opts.ArchiveWaitTimeout = limiter, 30*time.Millisecond
	e.rebuild()
	if err := limiter.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.fetcher.respond(makeZip(t, "git"), nil)

	busy := e.createPresetResponse(seller, zipFields("프리셋", 0), makeZip(t, "v1"))
	expectError(t, busy, http.StatusServiceUnavailable, "SERVICE_BUSY")
	if busy.Header.Get("Retry-After") == "" {
		t.Errorf("503 has no Retry-After header")
	}
	expectError(t, e.createPresetResponse(seller, gitFields("Git", "https://github.com/octo/harness"), nil), http.StatusServiceUnavailable, "SERVICE_BUSY")
	if got := e.fetcher.sources(); len(got) != 0 {
		t.Errorf("fetcher called %d times while busy, want 0", len(got))
	}
	expectNoStoredFiles(t, e)

	limiter.Release()
	expectStatus(t, e.createPresetResponse(seller, zipFields("프리셋", 0), makeZip(t, "v1")), http.StatusCreated)
}

// hookFetcher returns body and runs before first, which lets a test change the DB in the middle of a submission.
type hookFetcher struct {
	body   []byte
	before func()
	calls  atomic.Int32
}

func (f *hookFetcher) Fetch(_ context.Context, _ preset.RepoSource) (io.ReadCloser, error) {
	f.calls.Add(1)
	if f.before != nil {
		f.before()
	}
	return io.NopCloser(bytes.NewReader(f.body)), nil
}

func TestPresetVersion_DeletedWhileFetching(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	e.reject(admin, p.LatestVersion.VersionID, "다시 제출하십시오.")
	fetcher := &hookFetcher{body: makeZip(t, "git")}
	fetcher.before = func() { expectStatus(t, e.deletePreset(seller, p.PresetID), http.StatusNoContent) }
	e.opts.RepoFetcher = fetcher
	e.rebuild()

	r := e.submitVersionResponse(seller, p.PresetID, map[string]string{"sourceType": "git", "repoUrl": "https://github.com/octo/harness"}, nil)
	expectError(t, r, http.StatusNotFound, "PRESET_NOT_FOUND")
	if n := storedFileCount(t, e.storageDir); n != 1 {
		t.Errorf("storage has %d files, want only the first version", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM preset_versions WHERE preset_id = ?`, p.PresetID); n != 1 {
		t.Errorf("versions = %d, want 1", n)
	}
}

func TestPresetVersion_NotSubmittable(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	deleted := e.createZipPreset(seller, 0, makeZip(t, "d"))
	e.reject(admin, deleted.LatestVersion.VersionID, "사유")
	expectStatus(t, e.deletePreset(seller, deleted.PresetID), http.StatusNoContent)

	for name, id := range map[string]string{"missing": missingPresetID, "not_uuid": "x", "deleted": deleted.PresetID} {
		t.Run(name, func(t *testing.T) {
			r := e.submitVersionResponse(seller, id, map[string]string{"sourceType": "zip"}, makeZip(t, "v2"))
			expectError(t, r, http.StatusNotFound, "PRESET_NOT_FOUND")
		})
	}
	expectNoStoredFilesExcept(t, e, 1)
}

func expectNoStoredFilesExcept(t *testing.T, e *testEnv, want int) {
	t.Helper()
	if n := storedFileCount(t, e.storageDir); n != want {
		t.Errorf("storage has %d files, want %d", n, want)
	}
}

func TestPresetVersion_ConcurrentSubmissions(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	for round := range concurrencyRounds {
		p := e.createZipPreset(seller, 0, makeZip(t, fmt.Sprint("base", round)))
		e.reject(admin, p.LatestVersion.VersionID, "다시")
		var codes [2]int
		runConcurrently(
			func() {
				codes[0] = e.submitVersionResponse(seller, p.PresetID, map[string]string{"sourceType": "zip"}, makeZip(t, "a")).Code
			},
			func() {
				codes[1] = e.submitVersionResponse(seller, p.PresetID, map[string]string{"sourceType": "zip"}, makeZip(t, "b")).Code
			},
		)
		created, conflict := 0, 0
		for _, c := range codes {
			switch c {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
				conflict++
			}
		}
		if created != 1 || conflict != 1 {
			t.Fatalf("round %d: codes = %v, want one 201 and one 409", round, codes)
		}
		if n := e.count(`SELECT COUNT(*) FROM preset_versions WHERE preset_id = ? AND status = 'pending'`, p.PresetID); n != 1 {
			t.Fatalf("round %d: pending versions = %d, want 1", round, n)
		}
	}
	if want := 2 * concurrencyRounds; storedFileCount(t, e.storageDir) != want {
		t.Errorf("storage has %d files, want %d (the loser's file is removed)", storedFileCount(t, e.storageDir), want)
	}
}

func TestPresetReview_ConcurrentApproveAndReject(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	other := e.newAdmin()
	for round := range concurrencyRounds {
		p := e.createZipPreset(seller, 0, makeZip(t, fmt.Sprint("r", round)))
		var approve, reject *response
		runConcurrently(
			func() { approve = e.reviewResponse(admin, p.LatestVersion.VersionID, "approve", nil) },
			func() {
				reject = e.reviewResponse(other, p.LatestVersion.VersionID, "reject", map[string]string{"reason": "동시 반려"})
			},
		)
		ok := 0
		for _, r := range []*response{approve, reject} {
			switch {
			case r.Code == http.StatusOK:
				ok++
			case r.Code != http.StatusConflict || r.errorCode() != "VERSION_NOT_PENDING":
				t.Fatalf("round %d: response = %s, want 200 or 409 VERSION_NOT_PENDING", round, r)
			}
		}
		if ok != 1 {
			t.Fatalf("round %d: approve=%d reject=%d, want exactly one 200", round, approve.Code, reject.Code)
		}
		public := e.getPublicPreset(p.PresetID).Code == http.StatusOK
		if public != (approve.Code == http.StatusOK) {
			t.Fatalf("round %d: public=%v but approve=%d", round, public, approve.Code)
		}
	}
}

// cancelOnRead cancels the request context when the handler starts reading the body, as a client that hangs up mid-upload.
type cancelOnRead struct {
	r      io.Reader
	cancel context.CancelFunc
}

func (c *cancelOnRead) Read(p []byte) (int, error) {
	c.cancel()
	return c.r.Read(p)
}

func TestPresetUpload_ClientGoneLeavesNoFileAndNoErrorLog(t *testing.T) {
	logs := &syncBuffer{}
	e := newEnv(t, withLogs(logs))
	seller := e.newAccount()
	e.fetcher.respond(makeZip(t, "git"), nil)
	cases := map[string][]formPart{
		"zip": zipParts("프리셋", makeZip(t, "v1")),
		"git": {textPart("title", "t"), textPart("description", "d"), textPart("priceKrw", "0"),
			textPart("sourceType", "git"), textPart("repoUrl", "https://github.com/octo/harness")},
	}
	for name, parts := range cases {
		t.Run(name, func(t *testing.T) {
			body, ct := multipartBody(parts)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest(http.MethodPost, "/v1/presets", &cancelOnRead{r: bytes.NewReader(body), cancel: cancel}).WithContext(ctx)
			req.Header.Set("Content-Type", ct)
			req.Header.Set("Authorization", bearer(seller.Token))
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, req)
			if rec.Code == http.StatusCreated || rec.Code >= 500 {
				t.Errorf("status = %d for a client that hung up, want a 4xx", rec.Code)
			}
			expectNoStoredFiles(t, e)
		})
	}
	if out := logs.String(); strings.Contains(out, "request failed") || strings.Contains(out, "upstream request failed") {
		t.Errorf("a client that hung up was logged as an error; log = %q", out)
	}
	if n := e.count(`SELECT COUNT(*) FROM presets`); n != 0 {
		t.Errorf("presets = %d, want 0", n)
	}
}
