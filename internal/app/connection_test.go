package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

type keyStatusView struct {
	Exists    bool   `json:"exists"`
	KeyPrefix string `json:"keyPrefix"`
}

func (e *testEnv) keyStatus(acc account) (*response, keyStatusView) {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/account/key", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusOK)
	var body keyStatusView
	r.decode(e.t, &body)
	return r, body
}

func (e *testEnv) accountKeyCells() [][]byte {
	e.t.Helper()
	rows, err := e.db.Query(`SELECT * FROM account_keys`)
	if err != nil {
		e.t.Fatalf("read account_keys: %v", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		e.t.Fatalf("account_keys columns: %v", err)
	}
	var cells [][]byte
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			e.t.Fatalf("scan account_keys: %v", err)
		}
		for _, v := range vals {
			switch x := v.(type) {
			case []byte:
				cells = append(cells, x)
			case string:
				cells = append(cells, []byte(x))
			default:
				cells = append(cells, []byte(fmt.Sprint(x)))
			}
		}
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("iterate account_keys: %v", err)
	}
	return cells
}

func TestAC11_Connection_FirstIssue(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, "my kit", answersPy)
	c := e.connect(acc, k.KitID)
	wantURL := testBaseURL + "/v1/remote/kits/" + k.KitID
	if !strings.HasPrefix(c.AccountKey, "mk_") {
		t.Errorf("accountKey = %q, want mk_ prefix", c.AccountKey)
	}
	if c.ManifestURL != wantURL {
		t.Errorf("manifestUrl = %q, want %q", c.ManifestURL, wantURL)
	}
	if !strings.Contains(c.Command, c.AccountKey) || !strings.Contains(c.Command, wantURL) {
		t.Errorf("command %q does not contain the key and manifestUrl", c.Command)
	}
	if !strings.Contains(c.Prompt, wantURL) || !strings.Contains(c.Prompt, "AI Kit") || strings.Contains(c.Prompt, "하네스") {
		t.Errorf("prompt %q: want manifestUrl and AI Kit, no 하네스", c.Prompt)
	}
	cells := e.accountKeyCells()
	if len(cells) == 0 {
		t.Fatalf("account_keys has no row")
	}
	for _, cell := range cells {
		if bytes.Contains(cell, []byte(c.AccountKey)) {
			t.Errorf("account_keys stores the raw key")
		}
	}
}

func TestAC12_Connection_SameKeyForSecondKit(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k1 := e.saveKit(acc, nil, answersPy)
	k2 := e.saveKit(acc, nil, answersGo)
	first := e.connect(acc, k1.KitID)
	second := e.connect(acc, k2.KitID)
	if second.AccountKey != first.AccountKey {
		t.Errorf("second accountKey = %q, want %q", second.AccountKey, first.AccountKey)
	}
}

func TestAC13_KeyStatus(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	if _, st := e.keyStatus(acc); st.Exists {
		t.Errorf("exists = true before any key")
	}
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	r, st := e.keyStatus(acc)
	if !st.Exists || len(key) < 8 || st.KeyPrefix != key[:8] {
		t.Errorf("status = %+v, want exists and keyPrefix %q", st, key[:min(8, len(key))])
	}
	if bytes.Contains(r.Body, []byte(key)) {
		t.Errorf("status body contains the raw key")
	}
}

func TestAC14_KeyRotate(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	oldKey := e.connect(acc, k.KitID).AccountKey
	newKey := e.rotateKey(acc)
	if newKey == oldKey {
		t.Errorf("rotated key equals the old key")
	}
	expectError(t, e.remote(oldKey, k.KitID), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
	expectStatus(t, e.remote(newKey, k.KitID), http.StatusOK)
}

func TestAC15_KeyRevoke(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	oldKey := e.connect(acc, k.KitID).AccountKey
	expectStatus(t, e.do(http.MethodDelete, "/v1/account/key", bearer(acc.Token), nil), http.StatusNoContent)
	expectError(t, e.remote(oldKey, k.KitID), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
	if _, st := e.keyStatus(acc); st.Exists {
		t.Errorf("exists = true after revoke")
	}
	if again := e.connect(acc, k.KitID).AccountKey; again == oldKey {
		t.Errorf("connection after revoke returned the revoked key")
	}
}

func TestAC16_Remote_Manifest(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, "remote kit", answersRich)
	key := e.connect(acc, k.KitID).AccountKey
	rv := e.remoteKit(key, k.KitID)
	if rv.KitID != k.KitID || rv.Name != "remote kit" || rv.Tool != "codex" || rv.Version != 1 || rv.SurveyVersion == "" || rv.UpdatedAt == "" {
		t.Errorf("manifest header = %+v, want kit fields", rv)
	}
	if len(rv.Fragments) == 0 {
		t.Fatalf("manifest has no fragments")
	}
	for _, f := range rv.Fragments {
		if f.Instruction == "" {
			t.Errorf("fragment %s has an empty instruction", f.ID)
		}
	}
}

func TestAC17_Remote_UsesCurrentInstruction(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	v2 := e.variant(catalogV2, nil)
	want := fragmentFromCatalog(t, v2.opts.Survey, "f-py").Instruction
	rv := v2.remoteKit(key, k.KitID)
	var got string
	for _, f := range rv.Fragments {
		if f.ID == "f-py" {
			got = f.Instruction
		}
	}
	if got != want {
		t.Errorf("f-py instruction = %q, want %q", got, want)
	}
	if rv.Version != k.Version {
		t.Errorf("version = %d, want %d", rv.Version, k.Version)
	}
}

func TestAC26_CacheControlNoStore(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	conn := e.connectResponse(acc, k.KitID)
	expectStatus(t, conn, http.StatusOK)
	var c connectionView
	conn.decode(t, &c)
	status := e.do(http.MethodGet, "/v1/account/key", bearer(acc.Token), nil)
	expectStatus(t, status, http.StatusOK)
	rotate := e.do(http.MethodPost, "/v1/account/key", bearer(acc.Token), nil)
	expectStatus(t, rotate, http.StatusCreated)
	var rotated struct {
		AccountKey string `json:"accountKey"`
	}
	rotate.decode(t, &rotated)
	remote := e.remote(rotated.AccountKey, k.KitID)
	expectStatus(t, remote, http.StatusOK)
	for name, r := range map[string]*response{"connection": conn, "key_status": status, "key_rotate": rotate, "remote": remote} {
		if got := r.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", name, got)
		}
	}
}

func TestEC08_WrongCredentialType(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	expectError(t, e.do(http.MethodGet, "/v1/survey", bearer(key), nil), http.StatusUnauthorized, "UNAUTHORIZED")
	expectError(t, e.remote(acc.Token, k.KitID), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
}

func TestEC22_Remote_InvalidKey(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	rotatedAway := e.connect(acc, k.KitID).AccountKey
	revoked := e.rotateKey(acc)
	expectStatus(t, e.do(http.MethodDelete, "/v1/account/key", bearer(acc.Token), nil), http.StatusNoContent)

	path := "/v1/remote/kits/" + k.KitID
	cases := []struct {
		name, path, auth string
	}{
		{"no_key", path, ""},
		{"no_bearer", path, rotatedAway},
		{"not_mk_prefix", path, "Bearer abc_" + strings.Repeat("x", 43)},
		{"unknown_key", path, "Bearer mk_" + strings.Repeat("A", 43)},
		{"rotated_key", path, bearer(rotatedAway)},
		{"revoked_key", path, bearer(revoked)},
		{"wrong_key_and_bad_kit_id", "/v1/remote/kits/not-a-uuid", "Bearer mk_" + strings.Repeat("B", 43)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.do(http.MethodGet, tc.path, tc.auth, nil), http.StatusUnauthorized, "INVALID_ACCOUNT_KEY")
		})
	}
}

func TestEC23_Remote_OtherAccountKey(t *testing.T) {
	e := newEnv(t)
	owner := e.newAccount()
	other := e.newAccount()
	k := e.saveKit(owner, nil, answersPy)
	otherKit := e.saveKit(other, nil, answersPy)
	otherKey := e.connect(other, otherKit.KitID).AccountKey
	expectError(t, e.remote(otherKey, k.KitID), http.StatusNotFound, "KIT_NOT_FOUND")
}

func warningsContain(ws []string, parts ...string) bool {
	return slices.ContainsFunc(ws, func(w string) bool {
		for _, p := range parts {
			if !strings.Contains(w, p) {
				return false
			}
		}
		return true
	})
}

func TestEC24_Remote_FragmentMissingFromCatalog(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	partial := e.saveKit(acc, nil, map[string][]string{"tool": {"claude"}, "lang": {"go", "py"}, "go_detail": {"none"}})
	gone := e.saveKit(acc, nil, map[string][]string{"tool": {"claude"}, "lang": {"ts"}})
	key := e.connect(acc, partial.KitID).AccountKey
	v2 := e.variant(catalogV2, nil)

	rv := v2.remoteKit(key, partial.KitID)
	var ids []string
	for _, f := range rv.Fragments {
		ids = append(ids, f.ID)
	}
	if !slices.Equal(ids, []string{"f-py"}) || !warningsContain(rv.Warnings, "f-go") {
		t.Errorf("partial: fragments=%v warnings=%q, want [f-py] and a warning naming f-go", ids, rv.Warnings)
	}

	r := v2.remote(key, gone.KitID)
	expectStatus(t, r, http.StatusOK)
	var raw map[string]json.RawMessage
	r.decode(t, &raw)
	if strings.TrimSpace(string(raw["fragments"])) != "[]" {
		t.Errorf("all missing: fragments = %s, want []", raw["fragments"])
	}
	var all remoteView
	r.decode(t, &all)
	if !warningsContain(all.Warnings, "f-ts") {
		t.Errorf("all missing: warnings %q do not name f-ts", all.Warnings)
	}
}

func TestEC25_Remote_SurveyVersionChanged(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	rv := e.variant(catalogV2, nil).remoteKit(key, k.KitID)
	if rv.SurveyVersion != "test-1" {
		t.Errorf("surveyVersion = %q, want stored test-1", rv.SurveyVersion)
	}
	if !warningsContain(rv.Warnings, "test-1", "test-2") {
		t.Errorf("warnings %q do not name both versions", rv.Warnings)
	}
}

func TestEC26_KeyRevokeOrRotateWithoutKey(t *testing.T) {
	e := newEnv(t)
	t.Run("revoke", func(t *testing.T) {
		acc := e.newAccount()
		expectStatus(t, e.do(http.MethodDelete, "/v1/account/key", bearer(acc.Token), nil), http.StatusNoContent)
	})
	t.Run("rotate", func(t *testing.T) {
		acc := e.newAccount()
		r := e.do(http.MethodPost, "/v1/account/key", bearer(acc.Token), nil)
		expectStatus(t, r, http.StatusCreated)
		var body struct {
			AccountKey string `json:"accountKey"`
		}
		r.decode(t, &body)
		if !strings.HasPrefix(body.AccountKey, "mk_") {
			t.Errorf("accountKey = %q, want a new mk_ key", body.AccountKey)
		}
	})
}

func TestEC32_Connection_ConcurrentFirstIssue(t *testing.T) {
	e := newEnv(t)
	for round := range concurrencyRounds {
		acc := e.newAccount()
		k1 := e.saveKit(acc, nil, answersPy)
		k2 := e.saveKit(acc, nil, answersGo)
		var r1, r2 *response
		runConcurrently(
			func() { r1 = e.connectResponse(acc, k1.KitID) },
			func() { r2 = e.connectResponse(acc, k2.KitID) },
		)
		if r1.Code != http.StatusOK || r2.Code != http.StatusOK {
			t.Errorf("round %d: statuses = %s / %s, want 200 200", round, r1, r2)
			continue
		}
		var c1, c2 connectionView
		r1.decode(t, &c1)
		r2.decode(t, &c2)
		if c1.AccountKey == "" || c1.AccountKey != c2.AccountKey {
			t.Errorf("round %d: keys %q / %q, want the same key", round, c1.AccountKey, c2.AccountKey)
		}
		if n := e.count(`SELECT COUNT(*) FROM account_keys WHERE account_id = ?`, acc.ID); n != 1 {
			t.Errorf("round %d: account_keys rows = %d, want 1", round, n)
		}
		expectStatus(t, e.remote(c1.AccountKey, k1.KitID), http.StatusOK)
	}
}

func TestEC34_Connection_EncryptionSecretChanged(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	oldKey := e.connect(acc, k.KitID).AccountKey
	changed := e.variant("", func(c *app.Config) { c.KeyEncryptionSecret = "changed-key-secret-0123456789abcdef-0123" })

	expectError(t, changed.connectResponse(acc, k.KitID), http.StatusInternalServerError, "INTERNAL_ERROR")
	expectStatus(t, changed.remote(oldKey, k.KitID), http.StatusOK)
	newKey := changed.rotateKey(acc)
	if got := changed.connect(acc, k.KitID).AccountKey; got != newKey {
		t.Errorf("connection after rotate = %q, want %q", got, newKey)
	}
}

func TestEC35_Connection_SwappedCiphertext(t *testing.T) {
	e := newEnv(t)
	victim := e.newAccount()
	other := e.newAccount()
	vk := e.saveKit(victim, nil, answersPy)
	ok := e.saveKit(other, nil, answersPy)
	e.connect(victim, vk.KitID)
	otherKey := e.connect(other, ok.KitID).AccountKey
	if _, err := e.db.Exec(`UPDATE account_keys SET key_ciphertext = (SELECT key_ciphertext FROM account_keys WHERE account_id = ?) WHERE account_id = ?`, other.ID, victim.ID); err != nil {
		t.Fatalf("swap ciphertext: %v", err)
	}
	r := e.connectResponse(victim, vk.KitID)
	expectError(t, r, http.StatusInternalServerError, "INTERNAL_ERROR")
	if bytes.Contains(r.Body, []byte(otherKey)) {
		t.Errorf("response leaks the other account's key")
	}
}
