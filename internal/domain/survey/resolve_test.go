package survey_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

func ruleReason(f survey.ComposedFragment, ruleID string) bool {
	return slices.ContainsFunc(f.Reasons, func(r survey.Reason) bool { return r.RuleID == ruleID })
}

func TestSR04_Compose_ReplacedFragmentKeepsRuleReason(t *testing.T) {
	s := mustLoad(t, "catalog_v1.json")
	cases := []struct {
		name string
		opts []string
	}{
		{"replacement_is_new", []string{"opt-a", "opt-b"}},
		{"replacement_already_present", []string{"opt-a", "opt-b", "opt-c"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := mustCompose(t, s, extras(tc.opts...))
			f, n := findFragment(c, "f-c")
			if n != 1 {
				t.Fatalf("f-c count = %d, want 1 (fragments %v)", n, fragmentIDs(c))
			}
			if !ruleReason(f, "r-replace") {
				t.Errorf("f-c reasons %+v have no ruleId r-replace", f.Reasons)
			}
		})
	}
}

func TestSR07_Resolve_WarningOrder(t *testing.T) {
	s := mustLoad(t, "catalog_v3_unvetted.json")
	res := s.Resolve("claude", "test-1", []string{"f-go", "gone-fragment", "f-py"})

	ids := make([]string, 0, len(res.Fragments))
	for _, f := range res.Fragments {
		ids = append(ids, f.ID)
	}
	if !slices.Equal(ids, []string{"f-go"}) {
		t.Errorf("fragments = %v, want only f-go", ids)
	}
	if len(res.Warnings) != 3 {
		t.Fatalf("warnings = %q, want 3 entries", res.Warnings)
	}
	wantInOrder := []string{"gone-fragment", "f-py", "test-1"}
	for i, want := range wantInOrder {
		if !strings.Contains(res.Warnings[i], want) {
			t.Errorf("warnings[%d] = %q, want it to name %q (missing, then unvetted, then version)", i, res.Warnings[i], want)
		}
	}
	if res.Warnings[0] == res.Warnings[1] {
		t.Errorf("missing and unvetted warnings should read differently: %q", res.Warnings)
	}
}

func TestFD01_Resolve_UnvettedExternalExcluded(t *testing.T) {
	s := mustLoad(t, "catalog_v3_unvetted.json")
	res := s.Resolve("claude", "test-3", []string{"f-py", "f-go"})
	if len(res.Fragments) != 1 || res.Fragments[0].ID != "f-go" {
		t.Errorf("fragments = %+v, want only f-go", res.Fragments)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "f-py") {
		t.Errorf("warnings = %q, want one warning naming f-py", res.Warnings)
	}
}
