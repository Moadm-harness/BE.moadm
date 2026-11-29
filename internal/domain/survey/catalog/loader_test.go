package catalog_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey/catalog"
)

// Why: the FE quiz (FE.moadm src/lib/quiz.ts recommendKit) is the source of the question set,
// so the real catalog must compose the same kit for the same answers.
func TestIssue17_RealSurveyComposesLikeFEQuiz(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	workflow := []string{"flow-fast", "flow-plan-first", "flow-strict"}
	cases := []struct {
		name    string
		answers survey.Answers
		want    []string
		absent  []string
	}{
		{
			name:    "webapp unique none deploy",
			answers: survey.Answers{"tool": {"claude"}, "goal": {"webapp"}, "screen": {"unique"}, "level": {"none"}, "pain": {"deploy"}},
			want:    []string{"connect-deploy", "safety-key-vault", "expr-plain", "ui-no-ai-look", "verify-browser", "flow-plan-first", "memory-basic", "info-docs", "guard-basic", "safety-fragment-vetting"},
			absent:  []string{"ui-quality"},
		},
		{
			name:    "website brand",
			answers: survey.Answers{"tool": {"codex"}, "goal": {"website"}, "screen": {"brand"}, "level": {"ai-built"}, "pain": {"mistakes"}},
			want:    []string{"ui-brand", "ui-quality", "guard-basic", "flow-plan-first"},
			absent:  []string{"ui-no-ai-look", "safety-key-vault", "expr-plain"},
		},
		{
			name:    "automation dev errors",
			answers: survey.Answers{"tool": {"other"}, "goal": {"automation"}, "level": {"dev"}, "pain": {"errors"}},
			want:    []string{"flow-fast", "review-self", "review-simplify"},
			absent:  []string{"safety-key-vault", "expr-plain", "verify-browser"},
		},
		{
			name:    "dev who does not know where to start still plans first",
			answers: survey.Answers{"tool": {"claude"}, "goal": {"automation"}, "level": {"dev"}, "pain": {"start"}},
			want:    []string{"flow-plan-first"},
			absent:  []string{"flow-fast"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := s.Compose(tc.answers)
			if err != nil {
				t.Fatalf("Compose: %v", err)
			}
			var got []string
			for _, f := range c.Fragments {
				got = append(got, f.ID)
			}
			for _, id := range tc.want {
				if !slices.Contains(got, id) {
					t.Errorf("fragments %v do not contain %q", got, id)
				}
			}
			for _, id := range tc.absent {
				if slices.Contains(got, id) {
					t.Errorf("fragments %v must not contain %q", got, id)
				}
			}
			n := 0
			for _, id := range got {
				if slices.Contains(workflow, id) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("want exactly one workflow fragment, got %d in %v", n, got)
			}
		})
	}
}

func TestIssue17_RealSurveyHidesScreenForAutomation(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	_, err = s.Compose(survey.Answers{"tool": {"claude"}, "goal": {"automation"}, "screen": {"clean"}, "level": {"none"}, "pain": {"start"}})
	var ae *survey.AnswersError
	if !errors.As(err, &ae) {
		t.Fatalf("want AnswersError, got %v", err)
	}
	if len(ae.Details) != 1 || ae.Details[0].QuestionID != "screen" || ae.Details[0].Reason != survey.ReasonHidden {
		t.Errorf("details = %+v, want screen:hidden", ae.Details)
	}
}

func TestAC25_Load_RealSurveyPassesCheck(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s == nil {
		t.Fatal("Load returned a nil survey")
	}
	if err := s.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	var toolOptions []string
	for _, q := range s.Questions {
		if q.ID != s.ToolQuestionID {
			continue
		}
		for _, o := range q.Options {
			toolOptions = append(toolOptions, o.ID)
		}
	}
	for _, want := range []string{"claude", "codex", "grok", "kimi", "opencode", "gemini", "antigravity"} {
		if !slices.Contains(toolOptions, want) {
			t.Errorf("tool options %v do not contain %q", toolOptions, want)
		}
	}
}
