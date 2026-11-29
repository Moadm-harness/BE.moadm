package catalog_test

import (
	"errors"
	"slices"
	"strings"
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

func pluginIDsOf(c survey.Composition) []string {
	ids := make([]string, 0, len(c.Plugins))
	for _, p := range c.Plugins {
		ids = append(ids, p.ID)
	}
	return ids
}

// quizAnswers builds answers for the FE quiz. screen is left out when empty, as the quiz hides it.
func quizAnswers(tool, goal, screen, level, pain string) survey.Answers {
	a := survey.Answers{"tool": {tool}, "goal": {goal}, "level": {level}, "pain": {pain}}
	if screen != "" {
		a["screen"] = []string{screen}
	}
	return a
}

func TestPlugins_RealCatalogRecommendsByQuiz(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	compose := func(t *testing.T, a survey.Answers) survey.Composition {
		t.Helper()
		c, err := s.Compose(a)
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		return c
	}
	has := func(t *testing.T, ids []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.Contains(ids, w) {
				t.Errorf("plugins %v do not contain %q", ids, w)
			}
		}
	}
	lacks := func(t *testing.T, ids []string, banned ...string) {
		t.Helper()
		for _, b := range banned {
			if slices.Contains(ids, b) {
				t.Errorf("plugins %v contain %q", ids, b)
			}
		}
	}

	t.Run("beginner website gets design and plain explanations, no developer harness", func(t *testing.T) {
		c := compose(t, quizAnswers("claude", "website", "clean", "none", "start"))
		ids := pluginIDsOf(c)
		has(t, ids, "frontend-design", "explanatory-output-style", "feature-dev")
		lacks(t, ids, "common", "be-harness", "fe-harness", "code-review", "harness-settings")
		// Only the built-in marketplace is used, so nothing needs "marketplace add".
		for _, cmd := range c.InstallCommands {
			if strings.HasPrefix(cmd, "/plugin marketplace add") {
				t.Errorf("unexpected %q in %v", cmd, c.InstallCommands)
			}
		}
	})

	t.Run("developer web app gets the harnesses with common first", func(t *testing.T) {
		c := compose(t, quizAnswers("claude", "webapp", "brand", "dev", "errors"))
		ids := pluginIDsOf(c)
		has(t, ids, "common", "be-harness", "fe-harness", "code-review", "code-simplifier", "harness-settings", "playwright", "figma", "frontend-design")
		if slices.Index(ids, "common") > slices.Index(ids, "be-harness") || slices.Index(ids, "common") > slices.Index(ids, "fe-harness") {
			t.Errorf("common must come before the harnesses: %v", ids)
		}
		if len(c.InstallCommands) == 0 || c.InstallCommands[0] != "/plugin marketplace add kangmomin/harness-plugins" {
			t.Errorf("installCommands = %v, want the harness marketplace added first", c.InstallCommands)
		}
		for _, cmd := range c.InstallCommands {
			if cmd == "/plugin marketplace add anthropics/claude-plugins-official" {
				t.Errorf("the built-in marketplace must not be added: %v", c.InstallCommands)
			}
		}
	})

	t.Run("developer website gets the frontend harness only", func(t *testing.T) {
		ids := pluginIDsOf(compose(t, quizAnswers("claude", "website", "clean", "dev", "start")))
		has(t, ids, "fe-harness", "common")
		lacks(t, ids, "be-harness")
	})

	t.Run("worry about mistakes brings security guidance", func(t *testing.T) {
		has(t, pluginIDsOf(compose(t, quizAnswers("claude", "website", "clean", "none", "mistakes"))), "security-guidance")
	})

	t.Run("hard to share brings the deploy plugin", func(t *testing.T) {
		has(t, pluginIDsOf(compose(t, quizAnswers("claude", "website", "clean", "none", "deploy"))), "vercel")
	})

	t.Run("automation has no screen, so no design plugins", func(t *testing.T) {
		ids := pluginIDsOf(compose(t, quizAnswers("claude", "automation", "", "ai-built", "start")))
		has(t, ids, "feature-dev")
		lacks(t, ids, "frontend-design", "figma", "playwright")
	})

	t.Run("other tools get no plugins and no warning", func(t *testing.T) {
		for _, tool := range []string{"gemini", "other"} {
			c := compose(t, quizAnswers(tool, "webapp", "clean", "dev", "errors"))
			if len(c.Plugins) != 0 || len(c.InstallCommands) != 0 || len(c.Warnings) != 0 {
				t.Errorf("%s: plugins=%v commands=%v warnings=%v, want none", tool, c.Plugins, c.InstallCommands, c.Warnings)
			}
		}
	})
}

// A plugin whose core tag no option can produce would never be recommended. Catch that when the quiz changes.
func TestPlugins_EveryCoreTagCanBeProduced(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	produced := map[string]bool{}
	for _, q := range s.Questions {
		for _, o := range q.Options {
			for _, tag := range o.Tags {
				produced[tag] = true
			}
		}
	}
	for _, p := range s.Plugins {
		for _, entry := range p.Core {
			for _, tag := range strings.Split(entry, "+") {
				if !produced[tag] {
					t.Errorf("plugin %s: core tag %q is not on any option, so it can never be recommended", p.ID, tag)
				}
			}
		}
	}
}
