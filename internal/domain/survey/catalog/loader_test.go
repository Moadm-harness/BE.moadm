package catalog_test

import (
	"slices"
	"strings"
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

func TestPlugins_RealCatalogRecommendsByTag(t *testing.T) {
	s, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	base := map[string][]string{
		"tool": {"claude"}, "ui_build": {"no"}, "workflow": {"fast"}, "review": {"none"}, "memory": {"none"}, "info": {"none"},
		"verify": {"no"}, "autonomy": {"ask_often"}, "server_access": {"none"}, "new_fragments": {"vetted_only"}, "explain": {"normal"},
	}
	with := func(over map[string][]string) map[string][]string {
		a := map[string][]string{}
		for k, v := range base {
			a[k] = v
		}
		for k, v := range over {
			a[k] = v
		}
		return a
	}

	t.Run("backend with security review and GitHub", func(t *testing.T) {
		c, err := s.Compose(with(map[string][]string{"dev_area": {"backend"}, "review": {"security"}, "services": {"github"}}))
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		var ids []string
		for _, p := range c.Plugins {
			ids = append(ids, p.ID)
		}
		for _, want := range []string{"common", "be-harness", "security-guidance", "code-review", "github"} {
			if !slices.Contains(ids, want) {
				t.Errorf("plugins %v do not contain %q", ids, want)
			}
		}
		if slices.Contains(ids, "fe-harness") {
			t.Errorf("plugins %v contain fe-harness for a backend answer", ids)
		}
		if slices.Index(ids, "common") > slices.Index(ids, "be-harness") {
			t.Errorf("common must come before be-harness: %v", ids)
		}
		if len(c.InstallCommands) == 0 || c.InstallCommands[0] != "/plugin marketplace add kangmomin/harness-plugins" {
			t.Errorf("installCommands = %v, want the harness marketplace first", c.InstallCommands)
		}
		for _, cmd := range c.InstallCommands {
			if cmd == "/plugin marketplace add anthropics/claude-plugins-official" {
				t.Errorf("the built-in marketplace must not be added: %v", c.InstallCommands)
			}
		}
	})

	// Regression: with strict workflow, security review, and GitHub, nine plugins qualify. The GitHub one
	// the user picked must stay, and nothing may be cut without a warning.
	t.Run("explicit service choice survives the cap", func(t *testing.T) {
		c, err := s.Compose(with(map[string][]string{
			"dev_area": {"backend"}, "workflow": {"strict"}, "review": {"security"}, "services": {"github"},
		}))
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		var ids []string
		for _, p := range c.Plugins {
			ids = append(ids, p.ID)
		}
		if !slices.Contains(ids, "github") {
			t.Errorf("plugins %v lost the GitHub plugin the user picked", ids)
		}
		for _, w := range c.Warnings {
			if strings.Contains(w, "넘어 뺐습니다") && strings.Contains(w, "github") {
				t.Errorf("github was cut: %q", w)
			}
		}
	})

	t.Run("frontend answers do not bring the backend harness", func(t *testing.T) {
		c, err := s.Compose(with(map[string][]string{"dev_area": {"frontend"}}))
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		var ids []string
		for _, p := range c.Plugins {
			ids = append(ids, p.ID)
		}
		if !slices.Contains(ids, "fe-harness") || slices.Contains(ids, "be-harness") {
			t.Errorf("plugins = %v, want fe-harness and no be-harness", ids)
		}
	})

	t.Run("no tags means no plugins", func(t *testing.T) {
		c, err := s.Compose(base)
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		if len(c.Plugins) != 0 || len(c.InstallCommands) != 0 {
			t.Errorf("plugins=%v commands=%v, want none", c.Plugins, c.InstallCommands)
		}
	})

	t.Run("answers that are not Claude Code get no plugins and no warning", func(t *testing.T) {
		c, err := s.Compose(with(map[string][]string{"tool": {"gemini"}, "dev_area": {"frontend"}}))
		if err != nil {
			t.Fatalf("Compose: %v", err)
		}
		if len(c.Plugins) != 0 || len(c.Warnings) != 0 {
			t.Errorf("plugins=%v warnings=%v, want none", c.Plugins, c.Warnings)
		}
	})
}
