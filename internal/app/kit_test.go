package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const missingKitID = "5d0c3a8e-6b1f-4c2d-9e7a-1f2b3c4d5e6f"

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatalf("decode %s: %v", a, err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}

func TestAC03_Survey_Get(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	r := e.do(http.MethodGet, "/v1/survey", bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	var body struct {
		Version        string `json:"version"`
		ToolQuestionID string `json:"toolQuestionId"`
		Questions      []struct {
			ID     string          `json:"id"`
			ShowIf json.RawMessage `json:"showIf"`
		} `json:"questions"`
	}
	r.decode(t, &body)
	if body.Version == "" {
		t.Errorf("version is empty")
	}
	if len(body.Questions) == 0 || body.Questions[0].ID != body.ToolQuestionID || body.ToolQuestionID == "" {
		t.Fatalf("questions[0] is not the tool question (toolQuestionId=%q, body=%s)", body.ToolQuestionID, r.Body)
	}
	withShowIf := 0
	for _, q := range body.Questions {
		if len(q.ShowIf) > 0 && string(q.ShowIf) != "null" {
			withShowIf++
		}
	}
	if withShowIf == 0 {
		t.Errorf("no question has showIf")
	}
}

func TestAC04_Preview_DoesNotStore(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	before := e.count(`SELECT COUNT(*) FROM kits`)
	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), map[string]any{"answers": answersRich})
	expectStatus(t, r, http.StatusOK)
	var raw map[string]json.RawMessage
	r.decode(t, &raw)
	for _, key := range []string{"appliedRules", "warnings"} {
		if v := strings.TrimSpace(string(raw[key])); !strings.HasPrefix(v, "[") {
			t.Errorf("%s = %s, want an array", key, v)
		}
	}
	var c compositionView
	r.decode(t, &c)
	if c.Tool != "codex" || len(c.Fragments) == 0 {
		t.Errorf("composition tool=%q fragments=%v, want codex and fragments", c.Tool, c.fragmentIDs())
	}
	for _, f := range c.Fragments {
		if len(f.Reasons) == 0 {
			t.Errorf("fragment %s has no reasons", f.ID)
		}
	}
	if after := e.count(`SELECT COUNT(*) FROM kits`); after != before {
		t.Errorf("kits rows = %d, want %d", after, before)
	}
}

func TestAC05_SaveKit_MatchesPreview(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	want := e.preview(acc, answersRich)
	k := e.saveKit(acc, nil, answersRich)
	if k.Version != 1 {
		t.Errorf("version = %d, want 1", k.Version)
	}
	if !sameComposition(k.compositionView, want) {
		t.Errorf("saved composition = %+v, want preview %+v", k.compositionView, want)
	}
}

func TestAC06_ListKits_OwnNewestFirst(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	other := e.newAccount()
	first := e.saveKit(acc, "first", answersPy)
	e.clock.Advance(time.Second)
	second := e.saveKit(acc, "second", answersGo)
	e.saveKit(other, "other", answersPy)

	r := e.do(http.MethodGet, "/v1/kits", bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	var body struct {
		Kits []map[string]json.RawMessage `json:"kits"`
	}
	r.decode(t, &body)
	if len(body.Kits) != 2 {
		t.Fatalf("kits = %d items, want 2; body = %s", len(body.Kits), r.Body)
	}
	var ids []string
	for _, item := range body.Kits {
		for _, key := range []string{"kitId", "name", "tool", "version", "fragmentCount"} {
			if _, ok := item[key]; !ok {
				t.Errorf("list item has no %s: %v", key, item)
			}
		}
		var id string
		_ = json.Unmarshal(item["kitId"], &id)
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{second.KitID, first.KitID}) {
		t.Errorf("kit order = %v, want [%s %s]", ids, second.KitID, first.KitID)
	}
}

func TestAC07_GetKit_SnapshotSurvivesCatalogChange(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	saved := e.saveKitResponse(acc, nil, answersRich)
	expectStatus(t, saved, http.StatusCreated)
	var k kitView
	saved.decode(t, &k)

	got := e.getKit(acc, k.KitID)
	expectStatus(t, got, http.StatusOK)
	if !jsonEqual(t, got.Body, saved.Body) {
		t.Errorf("GET body = %s, want %s", got.Body, saved.Body)
	}
	v2 := e.variant(catalogV2, nil)
	after := v2.getKit(acc, k.KitID)
	expectStatus(t, after, http.StatusOK)
	if !jsonEqual(t, after.Body, saved.Body) {
		t.Errorf("GET body after catalog change = %s, want %s", after.Body, saved.Body)
	}
}

func TestAC08_UpdateKit_Answers(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	want := e.preview(acc, answersRich)

	r := e.do(http.MethodPut, "/v1/kits/"+k.KitID, bearer(acc.Token), map[string]any{"answers": answersRich})
	expectStatus(t, r, http.StatusOK)
	var updated kitView
	r.decode(t, &updated)
	if updated.Version != 2 {
		t.Errorf("version = %d, want 2", updated.Version)
	}
	if !sameComposition(updated.compositionView, want) {
		t.Errorf("updated composition = %+v, want preview %+v", updated.compositionView, want)
	}
	rv := e.remoteKit(key, k.KitID)
	var remoteIDs []string
	for _, f := range rv.Fragments {
		remoteIDs = append(remoteIDs, f.ID)
	}
	if !slices.Equal(remoteIDs, want.fragmentIDs()) {
		t.Errorf("remote fragments = %v, want %v", remoteIDs, want.fragmentIDs())
	}
}

func TestAC09_UpdateKit_NameOnly(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, "before", answersRich)
	e.clock.Advance(2 * time.Second)
	r := e.do(http.MethodPut, "/v1/kits/"+k.KitID, bearer(acc.Token), map[string]any{"name": "after"})
	expectStatus(t, r, http.StatusOK)
	var updated kitView
	r.decode(t, &updated)
	if updated.Name != "after" || updated.UpdatedAt == k.UpdatedAt || updated.UpdatedAt == "" {
		t.Errorf("name=%q updatedAt=%q, want after and a new updatedAt (was %q)", updated.Name, updated.UpdatedAt, k.UpdatedAt)
	}
	if updated.Version != k.Version || !sameComposition(updated.compositionView, k.compositionView) {
		t.Errorf("version or composition changed: %+v, want %+v", updated, k)
	}
}

func TestAC10_DeleteKit(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey

	r := e.do(http.MethodDelete, "/v1/kits/"+k.KitID, bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusNoContent)
	expectError(t, e.getKit(acc, k.KitID), http.StatusNotFound, "KIT_NOT_FOUND")
	expectError(t, e.remote(key, k.KitID), http.StatusNotFound, "KIT_NOT_FOUND")
	list := e.do(http.MethodGet, "/v1/kits", bearer(acc.Token), nil)
	expectStatus(t, list, http.StatusOK)
	if bytes.Contains(list.Body, []byte(k.KitID)) {
		t.Errorf("list still contains the deleted kit: %s", list.Body)
	}
	expectError(t, e.do(http.MethodDelete, "/v1/kits/"+k.KitID, bearer(acc.Token), nil), http.StatusNotFound, "KIT_NOT_FOUND")
}

func TestAC28_ListKits_EmptyArray(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	r := e.do(http.MethodGet, "/v1/kits", bearer(acc.Token), nil)
	expectStatus(t, r, http.StatusOK)
	var compact bytes.Buffer
	if err := json.Compact(&compact, r.Body); err != nil {
		t.Fatalf("compact body %s: %v", r.Body, err)
	}
	if compact.String() != `{"kits":[]}` {
		t.Errorf("body = %s, want {\"kits\":[]}", compact.String())
	}
}

func TestEC09_InvalidRequestBody(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	cases := []struct {
		name, path, body string
	}{
		{"not_json", "/v1/kits/preview", `not json`},
		{"missing_answers", "/v1/kits/preview", `{}`},
		{"answers_not_object", "/v1/kits/preview", `{"answers":["claude"]}`},
		{"answer_not_array", "/v1/kits/preview", `{"answers":{"tool":"claude","lang":["py"]}}`},
		{"unknown_field", "/v1/kits/preview", `{"answers":{"tool":["claude"],"lang":["py"]},"extra":1}`},
		{"trailing_data", "/v1/kits/preview", `{"answers":{"tool":["claude"],"lang":["py"]}} {}`},
		{"answers_null", "/v1/kits/preview", `{"answers":null}`},
		{"answer_value_null", "/v1/kits/preview", `{"answers":{"tool":null,"lang":["py"]}}`},
		{"save_answers_null", "/v1/kits", `{"answers":null}`},
		{"signup_missing_password", "/v1/auth/signup", `{"email":"x@example.com"}`},
		{"signup_not_json", "/v1/auth/signup", `email=x`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.do(http.MethodPost, tc.path, bearer(acc.Token), tc.body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
}

func TestEC10_PayloadTooLarge(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	big := strings.Repeat("a", 70*1024)
	cases := map[string]struct{ path, body string }{
		"preview": {"/v1/kits/preview", `{"answers":{"tool":["claude"],"lang":["` + big + `"]}}`},
		"signup":  {"/v1/auth/signup", `{"email":"big@example.com","password":"` + big + `"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.do(http.MethodPost, tc.path, bearer(acc.Token), tc.body), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		})
	}
}

func TestEC17_SaveKit_Name(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	fifty := strings.Repeat("가", 50)
	accepted := []struct {
		name string
		body string
		want string
	}{
		{"absent", `{"answers":{"tool":["claude"],"lang":["py"]}}`, "나만의 AI Kit"},
		{"null", `{"name":null,"answers":{"tool":["claude"],"lang":["py"]}}`, "나만의 AI Kit"},
		{"50_runes_trimmed", `{"name":"  ` + fifty + `  ","answers":{"tool":["claude"],"lang":["py"]}}`, fifty},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			r := e.do(http.MethodPost, "/v1/kits", bearer(acc.Token), tc.body)
			expectStatus(t, r, http.StatusCreated)
			var k kitView
			r.decode(t, &k)
			if k.Name != tc.want {
				t.Errorf("name = %q, want %q", k.Name, tc.want)
			}
		})
	}
	for name, kitName := range map[string]string{"empty": "", "spaces": "   ", "51_runes": strings.Repeat("가", 51), "control": "my\u0007kit"} {
		t.Run("reject_"+name, func(t *testing.T) {
			expectError(t, e.saveKitResponse(acc, kitName, answersPy), http.StatusBadRequest, "INVALID_KIT_NAME")
		})
	}
}

func TestEC18_SaveKit_LimitFifty(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	var last kitView
	for range 50 {
		last = e.saveKit(acc, nil, answersPy)
	}
	expectError(t, e.saveKitResponse(acc, nil, answersPy), http.StatusConflict, "KIT_LIMIT_EXCEEDED")
	expectStatus(t, e.do(http.MethodDelete, "/v1/kits/"+last.KitID, bearer(acc.Token), nil), http.StatusNoContent)
	expectStatus(t, e.saveKitResponse(acc, nil, answersPy), http.StatusCreated)
}

func TestEC19_OtherAccountKit(t *testing.T) {
	e := newEnv(t)
	owner := e.newAccount()
	intruder := e.newAccount()
	k := e.saveKit(owner, "mine", answersPy)
	original := e.getKit(owner, k.KitID)
	expectStatus(t, original, http.StatusOK)
	keysBefore := e.count(`SELECT COUNT(*) FROM account_keys`)

	path := "/v1/kits/" + k.KitID
	expectError(t, e.do(http.MethodGet, path, bearer(intruder.Token), nil), http.StatusNotFound, "KIT_NOT_FOUND")
	expectError(t, e.do(http.MethodPut, path, bearer(intruder.Token), map[string]any{"name": "stolen", "answers": answersGo}), http.StatusNotFound, "KIT_NOT_FOUND")
	expectError(t, e.do(http.MethodDelete, path, bearer(intruder.Token), nil), http.StatusNotFound, "KIT_NOT_FOUND")
	expectError(t, e.connectResponse(intruder, k.KitID), http.StatusNotFound, "KIT_NOT_FOUND")

	after := e.getKit(owner, k.KitID)
	expectStatus(t, after, http.StatusOK)
	if !jsonEqual(t, after.Body, original.Body) {
		t.Errorf("kit changed: %s, want %s", after.Body, original.Body)
	}
	if got := e.count(`SELECT COUNT(*) FROM account_keys`); got != keysBefore {
		t.Errorf("account_keys rows = %d, want %d", got, keysBefore)
	}
}

func TestEC20_KitNotFound(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	for _, id := range []string{missingKitID, "not-a-uuid"} {
		path := "/v1/kits/" + id
		t.Run(id, func(t *testing.T) {
			expectError(t, e.do(http.MethodGet, path, bearer(acc.Token), nil), http.StatusNotFound, "KIT_NOT_FOUND")
			expectError(t, e.do(http.MethodPut, path, bearer(acc.Token), map[string]any{"name": "x"}), http.StatusNotFound, "KIT_NOT_FOUND")
			expectError(t, e.do(http.MethodDelete, path, bearer(acc.Token), nil), http.StatusNotFound, "KIT_NOT_FOUND")
			expectError(t, e.connectResponse(acc, id), http.StatusNotFound, "KIT_NOT_FOUND")
		})
	}
}

func TestEC21_UpdateKit_InvalidLeavesKit(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	k := e.saveKit(acc, "keep", answersPy)
	original := e.getKit(acc, k.KitID)
	expectStatus(t, original, http.StatusOK)
	e.clock.Advance(2 * time.Second)

	path := "/v1/kits/" + k.KitID
	for _, body := range []string{`{}`, `{"name":null}`, `{"name":null,"answers":null}`} {
		expectError(t, e.do(http.MethodPut, path, bearer(acc.Token), body), http.StatusBadRequest, "INVALID_REQUEST")
	}
	expectError(t, e.do(http.MethodPut, path, bearer(acc.Token), `{"answers":{"tool":["nope"],"lang":["py"]}}`), http.StatusBadRequest, "INVALID_ANSWERS")

	after := e.getKit(acc, k.KitID)
	expectStatus(t, after, http.StatusOK)
	if !jsonEqual(t, after.Body, original.Body) {
		t.Errorf("kit changed after rejected updates: %s, want %s", after.Body, original.Body)
	}
}

func TestEC41_Preview_HiddenRequiredAndMultiParent(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	t.Run("hidden_required_unanswered", func(t *testing.T) {
		c := e.preview(acc, map[string][]string{"tool": {"claude"}, "lang": {"py"}})
		if c.Tool != "claude" {
			t.Errorf("tool = %q, want claude", c.Tool)
		}
	})
	t.Run("multi_parent_one_match", func(t *testing.T) {
		c := e.preview(acc, map[string][]string{"tool": {"claude"}, "lang": {"py", "go"}, "go_detail": {"testing"}})
		if !slices.Contains(c.fragmentIDs(), "f-go-test") {
			t.Errorf("fragments %v do not contain f-go-test", c.fragmentIDs())
		}
	})
}

func TestEC42_Preview_MultipleFailuresOrdered(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), `{"answers":{"zzz":["x"],"tool":["claude","claude"]}}`)
	expectError(t, r, http.StatusBadRequest, "INVALID_ANSWERS")
	var body struct {
		Details []struct {
			QuestionID string `json:"questionId"`
			Reason     string `json:"reason"`
		} `json:"details"`
	}
	_ = json.Unmarshal(r.Body, &body)
	var got []string
	for _, d := range body.Details {
		got = append(got, d.QuestionID+":"+d.Reason)
	}
	want := []string{"tool:duplicate", "lang:required", "zzz:unknown_question"}
	if !slices.Equal(got, want) {
		t.Errorf("details = %v, want %v", got, want)
	}
}

func TestEC31_SaveKit_ConcurrentAtLimit(t *testing.T) {
	e := newEnv(t)
	body, _ := json.Marshal(kitBody(nil, answersPy))
	for round := range concurrencyRounds {
		acc := e.newAccount()
		for range 49 {
			e.saveKit(acc, nil, answersPy)
		}
		var codes [2]int
		var errCodes [2]string
		save := func(i int) func() {
			return func() {
				r := e.do(http.MethodPost, "/v1/kits", bearer(acc.Token), body)
				codes[i], errCodes[i] = r.Code, r.errorCode()
			}
		}
		runConcurrently(save(0), save(1))
		got := codes[:]
		slices.Sort(got)
		if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
			t.Errorf("round %d: statuses = %v (codes %v), want [201 409]", round, codes, errCodes)
		}
		if !slices.Contains(errCodes[:], "KIT_LIMIT_EXCEEDED") {
			t.Errorf("round %d: error codes = %v, want KIT_LIMIT_EXCEEDED", round, errCodes)
		}
		if n := e.count(`SELECT COUNT(*) FROM kits WHERE account_id = ?`, acc.ID); n != 50 {
			t.Errorf("round %d: kits = %d, want 50", round, n)
		}
	}
}

func (e *testEnv) storedKit(kitID string) (map[string][]string, compositionView) {
	e.t.Helper()
	var answersJSON, compositionJSON string
	if err := e.db.QueryRow(`SELECT answers_json, composition_json FROM kits WHERE id = ?`, kitID).Scan(&answersJSON, &compositionJSON); err != nil {
		e.t.Fatalf("read kit row: %v", err)
	}
	var answers map[string][]string
	if err := json.Unmarshal([]byte(answersJSON), &answers); err != nil {
		e.t.Fatalf("decode answers_json %s: %v", answersJSON, err)
	}
	var c compositionView
	if err := json.Unmarshal([]byte(compositionJSON), &c); err != nil {
		e.t.Fatalf("decode composition_json %s: %v", compositionJSON, err)
	}
	return answers, c
}

func snapshotPart(c compositionView) compositionView {
	c.Tool, c.SurveyVersion = "", ""
	return c
}

func TestEC33_UpdateKit_Concurrent(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	previews := map[string]compositionView{"go": e.preview(acc, answersGo), "rich": e.preview(acc, answersRich)}
	inputs := map[string]map[string][]string{"go": answersGo, "rich": answersRich}

	put := func(kitID string, body any, code *int) func() {
		data, _ := json.Marshal(body)
		return func() { *code = e.do(http.MethodPut, "/v1/kits/"+kitID, bearer(acc.Token), data).Code }
	}

	for round := range concurrencyRounds {
		k := e.saveKit(acc, "start", answersPy)
		var c1, c2 int
		runConcurrently(put(k.KitID, map[string]any{"answers": answersGo}, &c1), put(k.KitID, map[string]any{"answers": answersRich}, &c2))
		if c1 != http.StatusOK || c2 != http.StatusOK {
			t.Errorf("round %d answers+answers: statuses = %d %d, want 200 200", round, c1, c2)
		}
		var final kitView
		got := e.getKit(acc, k.KitID)
		expectStatus(t, got, http.StatusOK)
		got.decode(t, &final)
		if final.Version != k.Version+2 {
			t.Errorf("round %d: version = %d, want %d", round, final.Version, k.Version+2)
		}
		answers, snap := e.storedKit(k.KitID)
		matched := ""
		for name, in := range inputs {
			if reflect.DeepEqual(answers, in) {
				matched = name
			}
		}
		if matched == "" {
			t.Errorf("round %d: answers_json %v matches neither request", round, answers)
		} else if !sameComposition(snapshotPart(snap), snapshotPart(previews[matched])) {
			t.Errorf("round %d: composition_json %+v, want preview of %s answers %+v", round, snap, matched, previews[matched])
		}

		k2 := e.saveKit(acc, "start", answersPy)
		runConcurrently(put(k2.KitID, map[string]any{"name": "renamed"}, &c1), put(k2.KitID, map[string]any{"answers": answersGo}, &c2))
		if c1 != http.StatusOK || c2 != http.StatusOK {
			t.Errorf("round %d name+answers: statuses = %d %d, want 200 200", round, c1, c2)
		}
		var final2 kitView
		got2 := e.getKit(acc, k2.KitID)
		expectStatus(t, got2, http.StatusOK)
		got2.decode(t, &final2)
		answers2, _ := e.storedKit(k2.KitID)
		if final2.Name != "renamed" || !reflect.DeepEqual(answers2, answersGo) || final2.Version != k2.Version+1 {
			t.Errorf("round %d: name=%q answers=%v version=%d, want renamed %v %d", round, final2.Name, answers2, final2.Version, answersGo, k2.Version+1)
		}
		for _, id := range []string{k.KitID, k2.KitID} {
			expectStatus(t, e.do(http.MethodDelete, "/v1/kits/"+id, bearer(acc.Token), nil), http.StatusNoContent)
		}
	}
}
