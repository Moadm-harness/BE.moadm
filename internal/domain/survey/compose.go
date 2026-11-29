package survey

import "slices"

const (
	ModeNative   = "native"
	ModeRuleText = "rule-text"
)

// Composition is the result of composing fragments from answers.
type Composition struct {
	Tool          string
	SurveyVersion string
	Fragments     []ComposedFragment
	AppliedRules  []AppliedRule
	Warnings      []string
	// Plugins and InstallCommands are filled only for Claude Code. Other tools cannot install its plugins.
	Plugins         []ComposedPlugin
	InstallCommands []string
}

// FragmentView is a catalog fragment as delivered to one AI tool.
type FragmentView struct {
	ID          string
	Category    string
	Name        string
	Description string
	Mode        string
}

// ComposedFragment is a selected fragment with its mode and reasons.
type ComposedFragment struct {
	FragmentView
	Reasons []Reason
}

// Reason tells why a fragment is in the composition.
type Reason struct {
	QuestionID string
	OptionID   string
	RuleID     string
}

// AppliedRule is a rule that changed the fragment set.
type AppliedRule struct {
	ID          string
	Description string
}

// Compose validates answers and composes fragments by the catalog rules.
func (s *Survey) Compose(answers Answers) (Composition, error) {
	if err := s.ValidateAnswers(answers); err != nil {
		return Composition{}, err
	}
	var tool string
	// Why: Check guarantees one tool answer, but a catalog that was only parsed may not.
	if picked := answers[s.ToolQuestionID]; len(picked) > 0 {
		tool = picked[0]
	}
	set := fragmentSet{}
	for _, q := range s.Questions {
		picked := answers[q.ID]
		for _, o := range q.Options {
			if !slices.Contains(picked, o.ID) {
				continue
			}
			for _, id := range o.Fragments {
				set.add(id, Reason{QuestionID: q.ID, OptionID: o.ID})
			}
		}
	}

	warnings := []string{}
	for _, f := range s.Fragments {
		if _, ok := set[f.ID]; ok && f.External && !f.Vetted {
			delete(set, f.ID)
			warnings = append(warnings, "검수되지 않은 외부 조각을 뺐습니다: "+f.Name)
		}
	}

	applied := map[string]bool{}
	for _, r := range s.Rules {
		if r.Type == RuleReplace && set.replace(r) {
			applied[r.ID] = true
		}
	}
	for grew := true; grew; {
		grew = false
		for _, r := range s.Rules {
			if r.Type == RuleImply && set.imply(r, s) {
				applied[r.ID], grew = true, true
			}
		}
	}
	for _, r := range s.Rules {
		if r.Type == RuleExclusive && set.exclusive(r) {
			applied[r.ID] = true
		}
	}

	c := Composition{
		Tool: tool, SurveyVersion: s.Version, Fragments: []ComposedFragment{}, AppliedRules: []AppliedRule{}, Warnings: warnings,
		Plugins: []ComposedPlugin{}, InstallCommands: []string{},
	}
	plugins, pluginWarnings := s.pickPlugins(answers)
	// Why: other tools cannot install Claude Code plugins. They get empty lists and no notice,
	// because warnings reach the AI tool through the remote manifest.
	if tool == ToolClaude {
		c.Warnings = append(c.Warnings, pluginWarnings...)
		c.Plugins = plugins
		ids := make([]string, 0, len(plugins))
		for _, p := range plugins {
			ids = append(ids, p.ID)
		}
		if len(plugins) > 0 {
			c.InstallCommands = s.installCommands(s.catalogPlugins(ids))
		}
	}
	for _, f := range s.Fragments {
		if reasons, ok := set[f.ID]; ok {
			c.Fragments = append(c.Fragments, ComposedFragment{FragmentView: viewOf(f, tool), Reasons: reasons})
			delete(set, f.ID)
		}
	}
	for _, r := range s.Rules {
		if applied[r.ID] {
			c.AppliedRules = append(c.AppliedRules, AppliedRule{ID: r.ID, Description: r.Description})
		}
	}
	return c, nil
}

func viewOf(f Fragment, tool string) FragmentView {
	mode := ModeNative
	if slices.Contains(f.UnsupportedTools, tool) {
		mode = ModeRuleText
	}
	return FragmentView{ID: f.ID, Category: f.Category, Name: f.Name, Description: f.Description, Mode: mode}
}

type fragmentSet map[string][]Reason

func (fs fragmentSet) add(id string, reasons ...Reason) {
	list := fs[id]
	for _, r := range reasons {
		if !slices.Contains(list, r) {
			list = append(list, r)
		}
	}
	fs[id] = list
}

func (fs fragmentSet) has(id string) bool {
	_, ok := fs[id]
	return ok
}

func (fs fragmentSet) replace(r Rule) bool {
	from, ok := fs[r.From]
	if !ok || !fs.hasAll(r.When) {
		return false
	}
	delete(fs, r.From)
	fs.add(r.To, from...)
	fs.add(r.To, Reason{RuleID: r.ID})
	return true
}

func (fs fragmentSet) hasAll(ids []string) bool {
	for _, id := range ids {
		if !fs.has(id) {
			return false
		}
	}
	return true
}

func (fs fragmentSet) imply(r Rule, s *Survey) bool {
	if fs.has(r.Add) {
		return false
	}
	triggered := slices.ContainsFunc(r.HasFragment, fs.has)
	if r.AnyRequiresKey {
		for id := range fs {
			if f, ok := s.fragment(id); ok && f.RequiresKey {
				triggered = true
				break
			}
		}
	}
	if !triggered {
		return false
	}
	fs.add(r.Add, Reason{RuleID: r.ID})
	return true
}

func (fs fragmentSet) exclusive(r Rule) bool {
	kept, changed := false, false
	for _, id := range r.Group {
		if !fs.has(id) {
			continue
		}
		if !kept {
			kept = true
			continue
		}
		delete(fs, id)
		changed = true
	}
	return changed
}
