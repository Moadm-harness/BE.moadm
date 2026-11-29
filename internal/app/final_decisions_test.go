package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
)

const catalogV3Unvetted = "catalog_v3_unvetted.json"

// busyEnv returns an env whose only hash slot is held by the test, so any request that reaches bcrypt gets SERVICE_BUSY.
type busyEnv struct {
	*testEnv
	limiter *hash.Limiter
}

func newBusyEnv(t *testing.T) *busyEnv {
	t.Helper()
	limiter := hash.NewLimiter(1)
	return &busyEnv{testEnv: newEnv(t, withLimiter(limiter, 50*time.Millisecond)), limiter: limiter}
}

func (b *busyEnv) holdSlot() {
	b.t.Helper()
	if err := b.limiter.Acquire(context.Background()); err != nil {
		b.t.Fatalf("pre-acquire limiter: %v", err)
	}
	b.t.Cleanup(b.limiter.Release)
}

func TestSR03_Login_FailurePathsStillHash(t *testing.T) {
	b := newBusyEnv(t)
	existing := uniqueEmail()
	expectStatus(t, b.signup(existing, testPassword), http.StatusCreated)
	b.holdSlot()

	cases := []struct {
		name, email, password string
	}{
		{"unknown_email", uniqueEmail(), testPassword},
		{"malformed_email", "not-an-email", testPassword},
		{"password_over_72_bytes", existing, strings.Repeat("p", 73)},
		{"wrong_password_existing_email", existing, "wrong-password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, b.login(tc.email, tc.password), http.StatusServiceUnavailable, "SERVICE_BUSY")
		})
	}

	t.Run("unparsable_body_never_reaches_hashing", func(t *testing.T) {
		expectError(t, b.do(http.MethodPost, "/v1/auth/login", "", "{"), http.StatusBadRequest, "INVALID_REQUEST")
	})
}

func TestSR05_Remote_NonUUIDKitID(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	for _, id := range []string{"not-a-uuid", "12345", "00000000-0000-0000-0000-00000000000z"} {
		expectError(t, e.remote(key, id), http.StatusNotFound, "KIT_NOT_FOUND")
	}
}

func TestSR06_Headers_NosniffOnEveryResponse(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	cases := []struct {
		name   string
		resp   *response
		status int
	}{
		{"ok", e.do(http.MethodGet, "/healthz", "", nil), http.StatusOK},
		{"authenticated_ok", e.do(http.MethodGet, "/v1/survey", bearer(acc.Token), nil), http.StatusOK},
		{"unauthorized", e.do(http.MethodGet, "/v1/survey", "", nil), http.StatusUnauthorized},
		{"invalid_account_key", e.remote("mk_bogus", "00000000-0000-4000-8000-000000000000"), http.StatusUnauthorized},
		{"not_found", e.do(http.MethodGet, "/v1/nowhere", "", nil), http.StatusNotFound},
		{"method_not_allowed", e.do(http.MethodPut, "/healthz", "", nil), http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.resp.Code != tc.status {
				t.Fatalf("status = %s, want %d", tc.resp, tc.status)
			}
			if got := tc.resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
		})
	}
}

func TestFD01_Remote_UnvettedFragmentExcluded(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	// opt-ext is dropped at save time, so the stored snapshot already carries one warning.
	answers := map[string][]string{"tool": {"claude"}, "lang": {"go", "py"}, "go_detail": {"none"}, "extras": {"opt-ext"}}
	k := e.saveKit(acc, nil, answers)
	key := e.connect(acc, k.KitID).AccountKey
	if !slices.Contains(k.fragmentIDs(), "f-py") || len(k.Warnings) != 1 {
		t.Fatalf("saved kit fragments=%v warnings=%q, want f-py kept and one stored warning", k.fragmentIDs(), k.Warnings)
	}

	v3 := e.variant(catalogV3Unvetted, nil)
	rv := v3.remoteKit(key, k.KitID)
	var ids []string
	for _, f := range rv.Fragments {
		ids = append(ids, f.ID)
	}
	if slices.Contains(ids, "f-py") || !slices.Contains(ids, "f-go") {
		t.Errorf("remote fragments = %v, want f-go kept and f-py (now unvetted) removed", ids)
	}
	if len(rv.Warnings) != 3 {
		t.Fatalf("warnings = %q, want stored warning, unvetted fragment, version difference", rv.Warnings)
	}
	if rv.Warnings[0] != k.Warnings[0] {
		t.Errorf("warnings[0] = %q, want the stored warning %q first", rv.Warnings[0], k.Warnings[0])
	}
	if !strings.Contains(rv.Warnings[1], "f-py") {
		t.Errorf("warnings[1] = %q, want it to name f-py", rv.Warnings[1])
	}
	if !strings.Contains(rv.Warnings[2], "test-1") || !strings.Contains(rv.Warnings[2], "test-3") {
		t.Errorf("warnings[2] = %q, want both survey versions", rv.Warnings[2])
	}

	t.Run("kit_read_keeps_snapshot", func(t *testing.T) {
		r := v3.getKit(acc, k.KitID)
		expectStatus(t, r, http.StatusOK)
		var got kitView
		r.decode(t, &got)
		if !sameComposition(got.compositionView, k.compositionView) {
			t.Errorf("kit read changed: got %+v, want the stored snapshot %+v", got.compositionView, k.compositionView)
		}
	})
}

func TestFD02_Login_CacheControlNoStore(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	expectStatus(t, e.verifyEmail(email), http.StatusOK)
	r := e.login(email, testPassword)
	expectStatus(t, r, http.StatusOK)
	if got := r.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("login Cache-Control = %q, want no-store", got)
	}
}

func TestFD03_BodyLimit_413StillLogged(t *testing.T) {
	logs := &syncBuffer{}
	e := newEnv(t, withLogs(logs))
	acc := e.newAccount()
	big := strings.Repeat("a", 70*1024)
	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), `{"answers":{"tool":["`+big+`"]}}`)
	expectError(t, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
	if got := r.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("413 X-Content-Type-Options = %q, want nosniff", got)
	}
	out := logs.String()
	found := false
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "path=/v1/kits/preview") && strings.Contains(line, "status=413") {
			found = true
		}
	}
	if !found {
		t.Errorf("access log has no 413 line for /v1/kits/preview; log = %q", out)
	}
}

func TestFD04_NewHandler_RejectsInvalidSurvey(t *testing.T) {
	e := newEnv(t)
	data, err := os.ReadFile(filepath.Join("..", "domain", "survey", "testdata", catalogV1))
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	// The rule points at a fragment that does not exist, so Parse succeeds but Check fails.
	broken, err := survey.Parse([]byte(strings.Replace(string(data), `"add": "f-implied"`, `"add": "f-does-not-exist"`, 1)))
	if err != nil {
		t.Fatalf("Parse(broken catalog): %v", err)
	}
	if err := broken.Check(); err == nil {
		t.Fatal("test catalog should fail Check")
	}

	defer func() {
		if recover() == nil {
			t.Error("NewHandler accepted a survey that fails Check, want it to refuse to start")
		}
	}()
	opts := e.opts
	opts.Survey = broken
	_ = app.NewHandler(e.cfg, e.db, opts)
}
