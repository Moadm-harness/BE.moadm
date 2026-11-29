package survey_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

// pluginSurvey builds a small catalog: tool, then one multi question whose options carry tags.
func pluginSurvey(t *testing.T, mutate func(s *survey.Survey)) *survey.Survey {
	t.Helper()
	s := survey.Survey{
		Version:        "t1",
		ToolQuestionID: "tool",
		Fragments:      []survey.Fragment{{ID: "f1", Category: "c", Name: "n", Description: "d", Instruction: "i", Vetted: true}},
		Questions: []survey.Question{
			{ID: "tool", Category: "tool", Text: "tool?", Type: survey.TypeSingle, Required: true, Options: []survey.Option{
				{ID: "claude", Label: "Claude", Fragments: []string{}},
				{ID: "codex", Label: "Codex", Fragments: []string{}},
			}},
			{ID: "area", Category: "area", Text: "area?", Type: survey.TypeMulti, Options: []survey.Option{
				{ID: "be", Label: "BE", Fragments: []string{}, Tags: []string{"backend", "quality"}},
				{ID: "fe", Label: "FE", Fragments: []string{}, Tags: []string{"frontend"}},
				{ID: "sec", Label: "Sec", Fragments: []string{}, Tags: []string{"security", "quality"}},
			}},
		},
		Marketplaces: []survey.Marketplace{
			{ID: "own", Source: "me/own"},
			{ID: "official", Source: "acme/official", Builtin: true},
		},
		Plugins: []survey.Plugin{
			{ID: "base", Marketplace: "own", Title: "base", Description: "d", Tags: []string{"dev"}, Core: []string{"dev"}, Vetted: true},
			{ID: "be-kit", Marketplace: "own", Title: "be", Description: "d", Tags: []string{"backend", "quality"}, Core: []string{"backend"}, Requires: []string{"base"}, Vetted: true},
			{ID: "fe-kit", Marketplace: "own", Title: "fe", Description: "d", Tags: []string{"frontend"}, Core: []string{"frontend"}, Vetted: true},
			{ID: "sec-kit", Marketplace: "official", Title: "sec", Description: "d", Tags: []string{"security"}, Core: []string{"security"}, Vetted: true},
			{ID: "risky", Marketplace: "official", Title: "risky", Description: "d", Tags: []string{"security"}, Core: []string{"security"}, Vetted: false},
		},
	}
	if mutate != nil {
		mutate(&s)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := survey.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func pluginIDs(c survey.Composition) []string {
	ids := []string{}
	for _, p := range c.Plugins {
		ids = append(ids, p.ID)
	}
	return ids
}

func composeFor(t *testing.T, s *survey.Survey, tool string, area ...string) survey.Composition {
	t.Helper()
	c, err := s.Compose(survey.Answers{"tool": {tool}, "area": area})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	return c
}

func TestPlugins_ScoreOrderAndRequiredFirst(t *testing.T) {
	s := pluginSurvey(t, nil)
	if err := s.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	c := composeFor(t, s, "claude", "be", "sec", "fe")
	// be-kit shares backend+quality (2), the others share 1. The required "base" goes before be-kit.
	want := []string{"base", "be-kit", "fe-kit", "sec-kit"}
	if got := pluginIDs(c); !slices.Equal(got, want) {
		t.Fatalf("plugins = %v, want %v", got, want)
	}
	if c.Plugins[0].RequiredBy != "be-kit" || len(c.Plugins[0].Matched) != 0 {
		t.Errorf("base = %+v, want RequiredBy be-kit and no matched tags", c.Plugins[0])
	}
	if got := c.Plugins[1].Matched; !slices.Equal(got, []string{"backend", "quality"}) {
		t.Errorf("be-kit matched = %v", got)
	}
}

func TestPlugins_NonCoreTagAloneDoesNotQualify(t *testing.T) {
	s := pluginSurvey(t, nil)
	// "sec" adds the tag "quality", which be-kit lists but does not treat as core.
	got := pluginIDs(composeFor(t, s, "claude", "sec"))
	if !slices.Equal(got, []string{"sec-kit"}) {
		t.Fatalf("plugins = %v, want only sec-kit", got)
	}
}

func TestPlugins_SameAnswersSameList(t *testing.T) {
	s := pluginSurvey(t, nil)
	first := pluginIDs(composeFor(t, s, "claude", "fe", "sec", "be"))
	for i := 0; i < 20; i++ {
		if got := pluginIDs(composeFor(t, s, "claude", "be", "fe", "sec")); !slices.Equal(got, first) {
			t.Fatalf("run %d: %v, want %v", i, got, first)
		}
	}
}

func TestPlugins_NoMatchGivesEmptyLists(t *testing.T) {
	s := pluginSurvey(t, nil)
	c := composeFor(t, s, "claude")
	if c.Plugins == nil || len(c.Plugins) != 0 || c.InstallCommands == nil || len(c.InstallCommands) != 0 {
		t.Errorf("plugins=%v commands=%v, want empty non-nil lists", c.Plugins, c.InstallCommands)
	}
}

func TestPlugins_CapKeepsBestMax(t *testing.T) {
	s := pluginSurvey(t, func(s *survey.Survey) {
		s.Plugins = nil
		for i := 0; i < survey.MaxPlugins+3; i++ {
			s.Plugins = append(s.Plugins, survey.Plugin{
				ID: fmt.Sprintf("p%02d", i), Marketplace: "official", Title: "t", Description: "d", Tags: []string{"frontend"}, Core: []string{"frontend"}, Vetted: true,
			})
		}
	})
	c := composeFor(t, s, "claude", "fe")
	if len(c.Plugins) != survey.MaxPlugins {
		t.Fatalf("got %d plugins, want %d", len(c.Plugins), survey.MaxPlugins)
	}
	// Equal scores keep catalog order.
	if c.Plugins[0].ID != "p00" || c.Plugins[survey.MaxPlugins-1].ID != fmt.Sprintf("p%02d", survey.MaxPlugins-1) {
		t.Errorf("order = %v", pluginIDs(c))
	}
	// The cut must be visible, never silent.
	want := fmt.Sprintf("추천 plugin이 %d개를 넘어 뺐습니다: p%02d, p%02d, p%02d", survey.MaxPlugins, survey.MaxPlugins, survey.MaxPlugins+1, survey.MaxPlugins+2)
	if !slices.Contains(c.Warnings, want) {
		t.Errorf("warnings = %v, want %q", c.Warnings, want)
	}
}

func TestPlugins_OtherToolsGetNoPlugins(t *testing.T) {
	s := pluginSurvey(t, nil)
	c := composeFor(t, s, "codex", "be")
	if len(c.Plugins) != 0 || len(c.InstallCommands) != 0 {
		t.Errorf("plugins=%v commands=%v, want none", c.Plugins, c.InstallCommands)
	}
	// Warnings reach the AI tool through the remote manifest, so a skipped recommendation stays silent.
	if len(c.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", c.Warnings)
	}
}

func TestPlugins_UnvettedIsDroppedWithWarning(t *testing.T) {
	s := pluginSurvey(t, nil)
	c := composeFor(t, s, "claude", "sec")
	if slices.Contains(pluginIDs(c), "risky") {
		t.Fatalf("unvetted plugin was picked: %v", pluginIDs(c))
	}
	if !slices.Contains(c.Warnings, "검수되지 않은 plugin을 뺐습니다: risky") {
		t.Errorf("warnings = %v", c.Warnings)
	}
}

func TestPlugins_InstallCommands(t *testing.T) {
	s := pluginSurvey(t, nil)
	c := composeFor(t, s, "claude", "be", "sec")
	want := []string{
		"/plugin marketplace add me/own",
		"/plugin install base@own",
		"/plugin install be-kit@own",
		"/plugin install sec-kit@official",
	}
	if !slices.Equal(c.InstallCommands, want) {
		t.Errorf("commands = %v, want %v", c.InstallCommands, want)
	}
}

func TestPlugins_ResolveReadsCurrentCatalog(t *testing.T) {
	s := pluginSurvey(t, nil)
	res := s.ResolvePlugins("claude", []string{"base", "gone", "risky", "sec-kit"})
	if len(res.Plugins) != 2 || res.Plugins[0].ID != "base" || res.Plugins[1].ID != "sec-kit" {
		t.Fatalf("plugins = %+v", res.Plugins)
	}
	wantWarnings := []string{"현재 설문에 없는 plugin을 뺐습니다: gone", "검수가 끝나지 않은 plugin을 뺐습니다: risky"}
	if !slices.Equal(res.Warnings, wantWarnings) {
		t.Errorf("warnings = %v, want %v", res.Warnings, wantWarnings)
	}
	wantCmds := []string{"/plugin marketplace add me/own", "/plugin install base@own", "/plugin install sec-kit@official"}
	if !slices.Equal(res.InstallCommands, wantCmds) {
		t.Errorf("commands = %v, want %v", res.InstallCommands, wantCmds)
	}
	if other := s.ResolvePlugins("codex", []string{"base"}); len(other.Plugins) != 0 || len(other.InstallCommands) != 0 {
		t.Errorf("non-claude resolution = %+v, want empty", other)
	}
}

// The catalog may gain a requires after a kit was saved. The saved list must still install the requirement first.
func TestPlugins_ResolveAddsRequiredPlugins(t *testing.T) {
	s := pluginSurvey(t, nil)
	res := s.ResolvePlugins("claude", []string{"be-kit"})
	if len(res.Plugins) != 2 || res.Plugins[0].ID != "base" || res.Plugins[1].ID != "be-kit" {
		t.Fatalf("plugins = %+v, want base then be-kit", res.Plugins)
	}
	want := []string{"/plugin marketplace add me/own", "/plugin install base@own", "/plugin install be-kit@own"}
	if !slices.Equal(res.InstallCommands, want) {
		t.Errorf("commands = %v, want %v", res.InstallCommands, want)
	}
}

func TestPlugins_CheckRejectsBadCatalog(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(s *survey.Survey)
		want   string // part of the error that proves the intended rule fired
	}{
		{"unknown marketplace", func(s *survey.Survey) { s.Plugins[0].Marketplace = "nope" }, `unknown marketplace "nope"`},
		{"unknown requires", func(s *survey.Survey) { s.Plugins[1].Requires = []string{"nope"} }, `unknown required plugin "nope"`},
		{"self requires", func(s *survey.Survey) { s.Plugins[0].Requires = []string{"base"} }, "requires itself"},
		{"cycle", func(s *survey.Survey) { s.Plugins[0].Requires = []string{"be-kit"} }, "form a cycle"},
		{"unvetted dependency", func(s *survey.Survey) { s.Plugins[1].Requires = []string{"risky"} }, `unvetted plugin "risky"`},
		{"duplicate plugin id", func(s *survey.Survey) { s.Plugins[2].ID = "base" }, "plugins[2]: needs a unique id"},
		{"unsafe plugin id", func(s *survey.Survey) { s.Plugins[2].ID = "fe; rm -rf /" }, "plugins[2]: needs a unique id"},
		{"newline in plugin id", func(s *survey.Survey) { s.Plugins[2].ID = "fe\n" }, "plugins[2]: needs a unique id"},
		{"flag-like plugin id", func(s *survey.Survey) { s.Plugins[2].ID = "-fe" }, "plugins[2]: needs a unique id"},
		{"url source", func(s *survey.Survey) { s.Marketplaces[0].Source = "https://evil.example/x" }, "marketplaces[0]"},
		{"three-part source", func(s *survey.Survey) { s.Marketplaces[0].Source = "a/b/c" }, "marketplaces[0]"},
		{"newline in source", func(s *survey.Survey) { s.Marketplaces[0].Source = "a/b\n" }, "marketplaces[0]"},
		{"flag-like source", func(s *survey.Survey) { s.Marketplaces[0].Source = "-x/y" }, "marketplaces[0]"},
		{"unsafe marketplace id", func(s *survey.Survey) { s.Marketplaces[0].ID = "own market" }, "marketplaces[0]"},
		{"duplicate marketplace", func(s *survey.Survey) { s.Marketplaces[1].ID = "own" }, "marketplaces[1]"},
		{"no core", func(s *survey.Survey) { s.Plugins[0].Core = nil }, "core is required"},
		{"core not in tags", func(s *survey.Survey) { s.Plugins[0].Core = []string{"other"} }, `core tag "other" must also be in tags`},
		{"no tags", func(s *survey.Survey) { s.Plugins[0].Tags, s.Plugins[0].Core = nil, nil }, "tags are required"},
		{"duplicate tag", func(s *survey.Survey) { s.Plugins[0].Tags = []string{"dev", "dev"} }, `tag "dev" is empty or listed twice`},
		{"empty option tag", func(s *survey.Survey) { s.Questions[1].Options[0].Tags = []string{""} }, "is empty or listed twice"},
		{"missing title", func(s *survey.Survey) { s.Plugins[0].Title = "" }, "title and description are required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := pluginSurvey(t, tc.mutate)
			err := s.Check()
			if err == nil {
				t.Fatalf("Check passed, want an error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Check error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// A core entry joined by "+" needs every tag. One of the tags alone must not qualify the plugin.
func TestPlugins_CoreEntryWithPlusNeedsAllTags(t *testing.T) {
	s := pluginSurvey(t, func(s *survey.Survey) {
		s.Plugins = append(s.Plugins, survey.Plugin{
			ID: "and-kit", Marketplace: "own", Title: "and", Description: "d",
			Tags: []string{"backend", "security"}, Core: []string{"backend+security"}, Vetted: true,
		})
	})
	if err := s.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if got := pluginIDs(composeFor(t, s, "claude", "be")); slices.Contains(got, "and-kit") {
		t.Errorf("backend alone picked and-kit: %v", got)
	}
	if got := pluginIDs(composeFor(t, s, "claude", "sec")); slices.Contains(got, "and-kit") {
		t.Errorf("security alone picked and-kit: %v", got)
	}
	if got := pluginIDs(composeFor(t, s, "claude", "be", "sec")); !slices.Contains(got, "and-kit") {
		t.Errorf("backend and security did not pick and-kit: %v", got)
	}
}

func TestPlugins_CheckRejectsCorePartOutsideTags(t *testing.T) {
	s := pluginSurvey(t, func(s *survey.Survey) {
		s.Plugins[1].Core = []string{"backend+missing"}
	})
	err := s.Check()
	if err == nil || !strings.Contains(err.Error(), `core tag "missing" must also be in tags`) {
		t.Fatalf("Check error = %v, want the missing core tag named", err)
	}
}
