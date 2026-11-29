package catalog_test

import (
	"slices"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey/catalog"
)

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
