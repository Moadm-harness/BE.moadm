package survey

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	TypeSingle    = "single"
	TypeMulti     = "multi"
	RuleReplace   = "replace"
	RuleImply     = "imply"
	RuleExclusive = "exclusive"
)

// Survey is the survey catalog: questions, fragments, and composition rules.
type Survey struct {
	Version        string        `json:"version"`
	ToolQuestionID string        `json:"toolQuestionId"`
	Fragments      []Fragment    `json:"fragments"`
	Questions      []Question    `json:"questions"`
	Rules          []Rule        `json:"rules"`
	Marketplaces   []Marketplace `json:"marketplaces,omitempty"`
	Plugins        []Plugin      `json:"plugins,omitempty"`

	idx index
}

// Fragment is one unit of an AI Kit.
type Fragment struct {
	ID               string   `json:"id"`
	Category         string   `json:"category"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Instruction      string   `json:"instruction"`
	RequiresKey      bool     `json:"requiresKey"`
	External         bool     `json:"external"`
	Vetted           bool     `json:"vetted"`
	UnsupportedTools []string `json:"unsupportedTools"`
}

// Question is one survey question.
type Question struct {
	ID       string   `json:"id"`
	Category string   `json:"category"`
	Text     string   `json:"text"`
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	ShowIf   *ShowIf  `json:"showIf,omitempty"`
	Options  []Option `json:"options"`
}

// ShowIf shows a question only when a previous answer matches.
type ShowIf struct {
	QuestionID string   `json:"questionId"`
	AnyOf      []string `json:"anyOf"`
}

// Option is one answer choice, the fragments it selects, and the tags it adds to the plugin match.
type Option struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Fragments []string `json:"fragments"`
	Tags      []string `json:"tags,omitempty"`
}

// Rule is a composition rule of type replace, imply, or exclusive.
type Rule struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Description    string   `json:"description"`
	When           []string `json:"when,omitempty"`
	From           string   `json:"from,omitempty"`
	To             string   `json:"to,omitempty"`
	HasFragment    []string `json:"hasFragment,omitempty"`
	AnyRequiresKey bool     `json:"anyRequiresKey,omitempty"`
	Add            string   `json:"add,omitempty"`
	Group          []string `json:"group,omitempty"`
}

type index struct {
	fragment map[string]int
	question map[string]int
	options  []map[string]bool
	plugin   map[string]int
}

// Parse decodes survey JSON and rejects unknown fields.
func Parse(data []byte) (*Survey, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var s Survey
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("parse survey: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse survey: data after the JSON object")
	}
	s.idx = buildIndex(&s)
	return &s, nil
}

func buildIndex(s *Survey) index {
	idx := index{fragment: map[string]int{}, question: map[string]int{}, options: make([]map[string]bool, len(s.Questions)), plugin: map[string]int{}}
	for i, p := range s.Plugins {
		if _, dup := idx.plugin[p.ID]; !dup {
			idx.plugin[p.ID] = i
		}
	}
	for i, f := range s.Fragments {
		if _, dup := idx.fragment[f.ID]; !dup {
			idx.fragment[f.ID] = i
		}
	}
	for i, q := range s.Questions {
		if _, dup := idx.question[q.ID]; !dup {
			idx.question[q.ID] = i
		}
		idx.options[i] = map[string]bool{}
		for _, o := range q.Options {
			idx.options[i][o.ID] = true
		}
	}
	return idx
}

func (s *Survey) fragment(id string) (Fragment, bool) {
	i, ok := s.idx.fragment[id]
	if !ok {
		return Fragment{}, false
	}
	return s.Fragments[i], true
}

func (s *Survey) hasOption(question int, option string) bool {
	return question < len(s.idx.options) && s.idx.options[question][option]
}

// Check validates the integrity of the catalog data.
func (s *Survey) Check() error {
	c := checker{s: s}
	if s.Version == "" {
		c.fail("version is empty")
	}
	c.fragments()
	c.questions()
	c.tool()
	c.rules()
	c.plugins()
	return errors.Join(c.errs...)
}

type checker struct {
	s    *Survey
	errs []error
}

func (c *checker) fail(format string, args ...any) {
	c.errs = append(c.errs, fmt.Errorf(format, args...))
}

func (c *checker) fragments() {
	seen := map[string]bool{}
	for i, f := range c.s.Fragments {
		if f.ID == "" {
			c.fail("fragments[%d]: id is empty", i)
			continue
		}
		if seen[f.ID] {
			c.fail("fragment %q: duplicate id", f.ID)
		}
		seen[f.ID] = true
		if f.Category == "" || f.Name == "" || f.Instruction == "" {
			c.fail("fragment %q: category, name, and instruction are required", f.ID)
		}
	}
}

func (c *checker) questions() {
	if len(c.s.Questions) == 0 {
		c.fail("no questions")
	}
	seen := map[string]bool{}
	for i, q := range c.s.Questions {
		if q.ID == "" {
			c.fail("questions[%d]: id is empty", i)
			continue
		}
		if seen[q.ID] {
			c.fail("question %q: duplicate id", q.ID)
		}
		seen[q.ID] = true
		if q.Text == "" || (q.Type != TypeSingle && q.Type != TypeMulti) || len(q.Options) == 0 {
			c.fail("question %q: needs text, type single or multi, and options", q.ID)
		}
		options := map[string]bool{}
		for _, o := range q.Options {
			if o.ID == "" || o.Label == "" || options[o.ID] {
				c.fail("question %q: option %q needs a unique id and a label", q.ID, o.ID)
			}
			options[o.ID] = true
			for _, id := range o.Fragments {
				c.knownFragment("question "+q.ID+" option "+o.ID, id)
			}
		}
		c.showIf(i, q)
	}
}

func (c *checker) showIf(pos int, q Question) {
	if q.ShowIf == nil {
		return
	}
	parent, ok := c.s.idx.question[q.ShowIf.QuestionID]
	if !ok || parent >= pos {
		c.fail("question %q: showIf must point to an earlier question", q.ID)
		return
	}
	if len(q.ShowIf.AnyOf) == 0 {
		c.fail("question %q: showIf.anyOf is empty", q.ID)
	}
	for _, opt := range q.ShowIf.AnyOf {
		if !c.s.hasOption(parent, opt) {
			c.fail("question %q: showIf option %q is not an option of %q", q.ID, opt, q.ShowIf.QuestionID)
		}
	}
}

func (c *checker) tool() {
	if len(c.s.Questions) == 0 {
		return
	}
	first := c.s.Questions[0]
	if c.s.ToolQuestionID == "" || first.ID != c.s.ToolQuestionID {
		c.fail("toolQuestionId must name the first question")
	}
	if !first.Required || first.Type != TypeSingle || first.ShowIf != nil {
		c.fail("tool question must be required, single, and without showIf")
	}
	tools := map[string]bool{}
	if pos, ok := c.s.idx.question[c.s.ToolQuestionID]; ok {
		tools = c.s.idx.options[pos]
	}
	for _, f := range c.s.Fragments {
		for _, t := range f.UnsupportedTools {
			if !tools[t] {
				c.fail("fragment %q: unsupported tool %q is not a tool option", f.ID, t)
			}
		}
	}
}

func (c *checker) rules() {
	seen := map[string]bool{}
	for i, r := range c.s.Rules {
		if r.ID == "" || seen[r.ID] || r.Description == "" {
			c.fail("rules[%d]: needs a unique id and a description", i)
		}
		seen[r.ID] = true
		where := "rule " + r.ID
		switch r.Type {
		case RuleReplace:
			if len(r.When) == 0 || r.From == "" || r.To == "" || r.From == r.To || len(r.HasFragment) > 0 || r.AnyRequiresKey || r.Add != "" || len(r.Group) > 0 {
				c.fail("%s: replace needs only when, from, and a different to", where)
			}
			for _, id := range append(append([]string{}, r.When...), r.From) {
				c.knownFragment(where, id)
			}
			c.target(where, r.To)
		case RuleImply:
			if (len(r.HasFragment) > 0) == r.AnyRequiresKey || r.Add == "" || len(r.When) > 0 || r.From != "" || r.To != "" || len(r.Group) > 0 {
				c.fail("%s: imply needs add and exactly one of hasFragment or anyRequiresKey", where)
			}
			for _, id := range r.HasFragment {
				c.knownFragment(where, id)
			}
			c.target(where, r.Add)
		case RuleExclusive:
			if len(r.Group) < 2 || len(r.When) > 0 || r.From != "" || r.To != "" || len(r.HasFragment) > 0 || r.AnyRequiresKey || r.Add != "" {
				c.fail("%s: exclusive needs only a group of two or more", where)
			}
			members := map[string]bool{}
			for _, id := range r.Group {
				if members[id] {
					c.fail("%s: fragment %q is listed twice", where, id)
				}
				members[id] = true
				c.knownFragment(where, id)
			}
		default:
			c.fail("%s: unknown type %q", where, r.Type)
		}
	}
}

func (c *checker) knownFragment(where, id string) {
	if _, ok := c.s.fragment(id); !ok {
		c.fail("%s: unknown fragment %q", where, id)
	}
}

func (c *checker) target(where, id string) {
	f, ok := c.s.fragment(id)
	if !ok {
		c.fail("%s: unknown fragment %q", where, id)
		return
	}
	// Why: rules run after the vetting step, so a rule must not bring back an unvetted external fragment.
	if f.External && !f.Vetted {
		c.fail("%s: target %q is an unvetted external fragment", where, id)
	}
}
