package survey_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func mustLoad(t *testing.T, name string) *survey.Survey {
	t.Helper()
	s, err := survey.Parse(readFixture(t, name))
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	if s == nil {
		t.Fatalf("Parse(%s) returned a nil survey", name)
	}
	if err := s.Check(); err != nil {
		t.Fatalf("Check(%s): %v", name, err)
	}
	return s
}

func mustCompose(t *testing.T, s *survey.Survey, answers survey.Answers) survey.Composition {
	t.Helper()
	c, err := s.Compose(answers)
	if err != nil {
		t.Fatalf("Compose(%v): %v", answers, err)
	}
	return c
}

func fragmentIDs(c survey.Composition) []string {
	ids := make([]string, 0, len(c.Fragments))
	for _, f := range c.Fragments {
		ids = append(ids, f.ID)
	}
	return ids
}

func findFragment(c survey.Composition, id string) (survey.ComposedFragment, int) {
	n := 0
	var found survey.ComposedFragment
	for _, f := range c.Fragments {
		if f.ID == id {
			found = f
			n++
		}
	}
	return found, n
}

func ruleIDs(c survey.Composition) []string {
	ids := make([]string, 0, len(c.AppliedRules))
	for _, r := range c.AppliedRules {
		ids = append(ids, r.ID)
	}
	return ids
}

func extras(opts ...string) survey.Answers {
	return survey.Answers{"tool": {"claude"}, "lang": {"py"}, "extras": opts}
}

func answerDetails(t *testing.T, err error) []survey.AnswerDetail {
	t.Helper()
	if err == nil {
		t.Fatalf("ValidateAnswers returned nil, want *survey.AnswersError")
	}
	var ae *survey.AnswersError
	if !errors.As(err, &ae) {
		t.Fatalf("error %v is not *survey.AnswersError", err)
	}
	return ae.Details
}

func TestAC18_Compose_ReplaceRule(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-a", "opt-b"))
	ids := fragmentIDs(c)
	if slices.Contains(ids, "f-b") {
		t.Errorf("fragments %v still contain f-b", ids)
	}
	if !slices.Contains(ids, "f-c") {
		t.Errorf("fragments %v do not contain f-c", ids)
	}
	if !slices.Contains(ruleIDs(c), "r-replace") {
		t.Errorf("appliedRules %v do not contain r-replace", ruleIDs(c))
	}
}

func TestAC19_Compose_ImplyHasFragment(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-trigger"))
	f, n := findFragment(c, "f-implied")
	if n != 1 {
		t.Fatalf("f-implied count = %d, want 1 (fragments %v)", n, fragmentIDs(c))
	}
	if !slices.ContainsFunc(f.Reasons, func(r survey.Reason) bool { return r.RuleID == "r-imply" }) {
		t.Errorf("f-implied reasons %+v do not contain ruleId r-imply", f.Reasons)
	}
}

func TestAC20_Compose_ImplyAnyRequiresKey(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-api"))
	if !slices.Contains(fragmentIDs(c), "f-vault") {
		t.Errorf("fragments %v do not contain the key vault fragment f-vault", fragmentIDs(c))
	}
}

func TestAC21_Compose_ExclusiveKeepsFirstOfGroup(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-ex2", "opt-ex1"))
	ids := fragmentIDs(c)
	if !slices.Contains(ids, "f-ex1") || slices.Contains(ids, "f-ex2") {
		t.Errorf("fragments %v, want f-ex1 only from the exclusive group", ids)
	}
}

func TestAC22_Compose_UnvettedExternalExcluded(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-ext"))
	if slices.Contains(fragmentIDs(c), "f-ext") {
		t.Errorf("fragments %v contain the unvetted external fragment", fragmentIDs(c))
	}
	if !slices.ContainsFunc(c.Warnings, func(w string) bool { return strings.Contains(w, "Unvetted External Pack") }) {
		t.Errorf("warnings %q do not name the excluded fragment", c.Warnings)
	}
}

func TestAC23_Compose_UnsupportedToolRuleText(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, survey.Answers{"tool": {"codex"}, "lang": {"py"}, "extras": {"opt-nocodex"}})
	f, n := findFragment(c, "f-nocodex")
	if n != 1 {
		t.Fatalf("f-nocodex count = %d, want 1 (fragments %v)", n, fragmentIDs(c))
	}
	if f.Mode != "rule-text" {
		t.Errorf("f-nocodex mode = %q, want rule-text", f.Mode)
	}
}

func TestAC24_Compose_DeterministicAcrossKeyOrder(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	inputs := []string{
		`{"tool":["claude"],"lang":["go","py"],"go_detail":["testing"],"extras":["opt-a","opt-b","opt-trigger","opt-api","opt-ex1","opt-ex2"]}`,
		`{"extras":["opt-a","opt-b","opt-trigger","opt-api","opt-ex1","opt-ex2"],"go_detail":["testing"],"lang":["go","py"],"tool":["claude"]}`,
	}
	var results []survey.Composition
	for _, in := range inputs {
		var a survey.Answers
		if err := json.Unmarshal([]byte(in), &a); err != nil {
			t.Fatalf("unmarshal answers: %v", err)
		}
		for range 10 {
			results = append(results, mustCompose(t, s, a))
		}
	}
	first := results[0]
	if len(first.Fragments) == 0 {
		t.Fatalf("composition has no fragments")
	}
	for i, c := range results[1:] {
		if !reflect.DeepEqual(fragmentIDs(c), fragmentIDs(first)) || !reflect.DeepEqual(ruleIDs(c), ruleIDs(first)) {
			t.Errorf("result %d = %v / %v, want %v / %v", i+1, fragmentIDs(c), ruleIDs(c), fragmentIDs(first), ruleIDs(first))
		}
	}
}

func TestEC11_ValidateAnswers_Unknown(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	cases := []struct {
		name    string
		answers survey.Answers
		want    survey.AnswerDetail
	}{
		{"unknown_question", survey.Answers{"tool": {"claude"}, "lang": {"py"}, "nope": {"x"}}, survey.AnswerDetail{QuestionID: "nope", Reason: "unknown_question"}},
		{"unknown_option", survey.Answers{"tool": {"claude"}, "lang": {"rust"}}, survey.AnswerDetail{QuestionID: "lang", Reason: "unknown_option"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := answerDetails(t, s.ValidateAnswers(tc.answers))
			if !slices.Contains(got, tc.want) {
				t.Errorf("details %+v do not contain %+v", got, tc.want)
			}
		})
	}
}

func TestEC12_ValidateAnswers_VisibleRequiredMissing(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	cases := []struct {
		name    string
		answers survey.Answers
		want    []survey.AnswerDetail
	}{
		{"empty_answers", survey.Answers{}, []survey.AnswerDetail{{QuestionID: "tool", Reason: "required"}, {QuestionID: "lang", Reason: "required"}}},
		{"empty_array", survey.Answers{"tool": {"claude"}, "lang": {}}, []survey.AnswerDetail{{QuestionID: "lang", Reason: "required"}}},
		{"visible_child_missing", survey.Answers{"tool": {"claude"}, "lang": {"go"}}, []survey.AnswerDetail{{QuestionID: "go_detail", Reason: "required"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := answerDetails(t, s.ValidateAnswers(tc.answers))
			for _, w := range tc.want {
				if !slices.Contains(got, w) {
					t.Errorf("details %+v do not contain %+v", got, w)
				}
			}
		})
	}
}

func TestEC13_ValidateAnswers_SingleTooMany(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	got := answerDetails(t, s.ValidateAnswers(survey.Answers{"tool": {"claude", "codex"}, "lang": {"py"}}))
	want := survey.AnswerDetail{QuestionID: "tool", Reason: "too_many"}
	if !slices.Contains(got, want) {
		t.Errorf("details %+v do not contain %+v", got, want)
	}
}

func TestEC14_ValidateAnswers_DuplicateOption(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	got := answerDetails(t, s.ValidateAnswers(survey.Answers{"tool": {"claude"}, "lang": {"py", "py"}}))
	want := survey.AnswerDetail{QuestionID: "lang", Reason: "duplicate"}
	if !slices.Contains(got, want) {
		t.Errorf("details %+v do not contain %+v", got, want)
	}
}

func TestEC15_ValidateAnswers_HiddenAnswered(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	cases := []struct {
		name    string
		answers survey.Answers
		want    survey.AnswerDetail
	}{
		{"parent_answer_not_in_anyOf", survey.Answers{"tool": {"claude"}, "lang": {"py"}, "go_detail": {"testing"}}, survey.AnswerDetail{QuestionID: "go_detail", Reason: "hidden"}},
		{"parent_hidden", survey.Answers{"tool": {"claude"}, "lang": {"py"}, "go_extra": {"bench"}}, survey.AnswerDetail{QuestionID: "go_extra", Reason: "hidden"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := answerDetails(t, s.ValidateAnswers(tc.answers))
			if !slices.Contains(got, tc.want) {
				t.Errorf("details %+v do not contain %+v", got, tc.want)
			}
		})
	}
}

func TestEC16_Compose_OptionalUnanswered(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	cases := map[string]survey.Answers{
		"missing":     {"tool": {"claude"}, "lang": {"py"}},
		"empty_array": {"tool": {"claude"}, "lang": {"py"}, "extras": {}},
	}
	for name, a := range cases {
		t.Run(name, func(t *testing.T) {
			c := mustCompose(t, s, a)
			if c.Tool != "claude" || !reflect.DeepEqual(fragmentIDs(c), []string{"f-py"}) {
				t.Errorf("composition tool=%q fragments=%v, want claude [f-py]", c.Tool, fragmentIDs(c))
			}
		})
	}
}

type mutation func(d map[string]any)

func at(v any, keys ...any) any {
	for _, k := range keys {
		switch key := k.(type) {
		case string:
			v = v.(map[string]any)[key]
		case int:
			v = v.([]any)[key]
		}
	}
	return v
}

func obj(v any, keys ...any) map[string]any {
	return at(v, keys...).(map[string]any)
}

func TestEC28_Check_RejectsInvalidCatalog(t *testing.T) {
	raw := readFixture(t, "catalog_v1.json")
	cases := []struct {
		name   string
		mutate mutation
	}{
		{"unknown_fragment_reference", func(d map[string]any) {
			obj(d, "questions", 1, "options", 0)["fragments"] = []any{"f-missing"}
		}},
		{"duplicate_fragment_id", func(d map[string]any) {
			frags := d["fragments"].([]any)
			d["fragments"] = append(frags, frags[0])
		}},
		{"duplicate_question_id", func(d map[string]any) {
			obj(d, "questions", 4)["id"] = "lang"
		}},
		{"showIf_unknown_question", func(d map[string]any) {
			obj(d, "questions", 2, "showIf")["questionId"] = "ghost"
		}},
		{"showIf_later_question", func(d map[string]any) {
			obj(d, "questions", 2)["showIf"] = map[string]any{"questionId": "extras", "anyOf": []any{"opt-a"}}
		}},
		{"tool_question_not_first", func(d map[string]any) {
			qs := d["questions"].([]any)
			qs[0], qs[1] = qs[1], qs[0]
		}},
		{"tool_question_not_required", func(d map[string]any) {
			obj(d, "questions", 0)["required"] = false
		}},
		{"tool_question_not_single", func(d map[string]any) {
			obj(d, "questions", 0)["type"] = "multi"
		}},
		{"tool_question_has_showIf", func(d map[string]any) {
			obj(d, "questions", 0)["showIf"] = map[string]any{"questionId": "lang", "anyOf": []any{"go"}}
		}},
		{"unsupportedTools_not_tool_option", func(d map[string]any) {
			obj(d, "fragments", 16)["unsupportedTools"] = []any{"vim"}
		}},
		{"unknown_rule_type", func(d map[string]any) {
			d["rules"] = append(d["rules"].([]any), map[string]any{"id": "r-merge", "type": "merge", "description": "x"})
		}},
		{"unknown_rule_field", func(d map[string]any) {
			obj(d, "rules", 0)["foo"] = 1
		}},
		{"replace_target_unvetted_external", func(d map[string]any) {
			obj(d, "rules", 0)["to"] = "f-ext"
		}},
		{"imply_target_unvetted_external", func(d map[string]any) {
			obj(d, "rules", 1)["add"] = "f-ext"
		}},
	}

	t.Run("baseline_fixture_is_valid", func(t *testing.T) {
		s, err := survey.Parse(raw)
		if err == nil && s != nil {
			err = s.Check()
		}
		if err != nil || s == nil {
			t.Fatalf("baseline fixture: survey=%v err=%v, want valid", s != nil, err)
		}
	})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var d map[string]any
			if err := json.Unmarshal(raw, &d); err != nil {
				t.Fatalf("unmarshal fixture: %v", err)
			}
			tc.mutate(d)
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatalf("marshal fixture: %v", err)
			}
			s, err := survey.Parse(data)
			if err == nil && s != nil {
				err = s.Check()
			}
			if err == nil {
				t.Errorf("Parse+Check accepted an invalid catalog (%s)", tc.name)
			}
		})
	}
}

func TestEC29_Compose_ImpliedFragmentInExclusiveGroup(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-ex2", "opt-trigger2"))
	ids := fragmentIDs(c)
	if !slices.Contains(ids, "f-ex1") || slices.Contains(ids, "f-ex2") {
		t.Errorf("fragments %v, want implied f-ex1 to win the exclusive group over f-ex2", ids)
	}
}

func TestEC30_Compose_ReplaceTargetAlreadyPresent(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	c := mustCompose(t, s, extras("opt-a", "opt-b", "opt-c"))
	f, n := findFragment(c, "f-c")
	if n != 1 {
		t.Fatalf("f-c count = %d, want 1 (fragments %v)", n, fragmentIDs(c))
	}
	hasOption := func(opt string) bool {
		return slices.ContainsFunc(f.Reasons, func(r survey.Reason) bool { return r.OptionID == opt })
	}
	if !hasOption("opt-c") || !hasOption("opt-b") {
		t.Errorf("f-c reasons %+v, want merged reasons from opt-c and opt-b", f.Reasons)
	}
}
