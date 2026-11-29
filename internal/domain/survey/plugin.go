package survey

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	// ToolClaude is the tool option that can install Claude Code plugins.
	ToolClaude = "claude"
	// MaxPlugins caps the plugins picked by tag score. Required plugins are added on top.
	MaxPlugins = 10
	// coreWeight makes a core tag count more than a shared broad tag.
	coreWeight = 2
)

var (
	pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	sourcePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// Marketplace is a Claude Code plugin marketplace. Builtin marketplaces need no "marketplace add".
type Marketplace struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Builtin bool   `json:"builtin,omitempty"`
}

// Plugin is a Claude Code plugin in the catalog. ID is the plugin name inside its marketplace.
type Plugin struct {
	ID          string `json:"id"`
	Marketplace string `json:"marketplace"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Tags all raise the score. Core lists what qualifies the plugin: at least one entry must match.
	// An entry is one tag, or tags joined by "+" that must all be present ("backend+dev").
	// Why: broad tags such as "quality" must not bring a frontend plugin into a backend kit,
	// and a developer harness must not be offered to a beginner who only builds a web app.
	Tags     []string `json:"tags"`
	Core     []string `json:"core"`
	Requires []string `json:"requires,omitempty"`
	Vetted   bool     `json:"vetted"`
}

// ComposedPlugin is a plugin picked for a kit. Matched lists the tags that selected it.
// RequiredBy names the plugin that pulled it in when no tag matched.
type ComposedPlugin struct {
	ID          string
	Marketplace string
	Title       string
	Description string
	Matched     []string
	RequiredBy  string
}

// ResolvedPlugin is a saved plugin read through the current catalog.
type ResolvedPlugin struct {
	ID          string
	Marketplace string
	Title       string
	Description string
}

// PluginResolution is the current view of a saved kit's plugins.
type PluginResolution struct {
	Plugins         []ResolvedPlugin
	InstallCommands []string
	Warnings        []string
}

func (s *Survey) plugin(id string) (Plugin, bool) {
	i, ok := s.idx.plugin[id]
	if !ok {
		return Plugin{}, false
	}
	return s.Plugins[i], true
}

func (s *Survey) marketplace(id string) (Marketplace, bool) {
	for _, m := range s.Marketplaces {
		if m.ID == id {
			return m, true
		}
	}
	return Marketplace{}, false
}

// answerTags collects the tags of every picked option.
func (s *Survey) answerTags(answers Answers) map[string]bool {
	tags := map[string]bool{}
	for _, q := range s.Questions {
		picked := answers[q.ID]
		for _, o := range q.Options {
			if slices.Contains(picked, o.ID) {
				for _, t := range o.Tags {
					tags[t] = true
				}
			}
		}
	}
	return tags
}

// coreMatches reports whether every tag of a core entry is among the answer tags.
func coreMatches(entry string, tags map[string]bool) bool {
	for _, t := range strings.Split(entry, "+") {
		if !tags[t] {
			return false
		}
	}
	return true
}

type pluginHit struct {
	plugin  Plugin
	matched []string
	score   int
}

// pickPlugins scores vetted plugins by the answer tags they share (core tags count double), keeps the best MaxPlugins,
// and puts each plugin's required plugins before it so the install order works.
func (s *Survey) pickPlugins(answers Answers) ([]ComposedPlugin, []string) {
	tags := s.answerTags(answers)
	var hits []pluginHit
	warnings := []string{}
	for _, p := range s.Plugins {
		var matched []string
		for _, t := range p.Tags {
			if tags[t] {
				matched = append(matched, t)
			}
		}
		coreHits := 0
		for _, entry := range p.Core {
			if coreMatches(entry, tags) {
				coreHits++
			}
		}
		if coreHits == 0 {
			continue
		}
		// Why: an unvetted plugin runs code on the user's machine, so it is never recommended.
		if !p.Vetted {
			warnings = append(warnings, "검수되지 않은 plugin을 뺐습니다: "+p.ID)
			continue
		}
		score := len(matched) + coreHits*(coreWeight-1)
		hits = append(hits, pluginHit{plugin: p, matched: matched, score: score})
	}
	// Why: a stable sort keeps catalog order for equal scores, so the same answers give the same list.
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > MaxPlugins {
		// Why: a plugin the user asked for must not vanish without a trace.
		dropped := make([]string, 0, len(hits)-MaxPlugins)
		for _, h := range hits[MaxPlugins:] {
			dropped = append(dropped, h.plugin.ID)
		}
		warnings = append(warnings, fmt.Sprintf("추천 plugin이 %d개를 넘어 뺐습니다: %s", MaxPlugins, strings.Join(dropped, ", ")))
		hits = hits[:MaxPlugins]
	}

	direct := map[string][]string{}
	for _, h := range hits {
		direct[h.plugin.ID] = h.matched
	}
	out := []ComposedPlugin{}
	seen := map[string]bool{}
	var add func(p Plugin, by string)
	add = func(p Plugin, by string) {
		if seen[p.ID] {
			return
		}
		seen[p.ID] = true
		for _, id := range p.Requires {
			// Check rejects missing or unvetted dependencies, so this guard only protects catalogs that skipped Check.
			if dep, ok := s.plugin(id); ok && dep.Vetted {
				add(dep, p.ID)
			}
		}
		cp := ComposedPlugin{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description, Matched: direct[p.ID]}
		if len(cp.Matched) == 0 {
			cp.RequiredBy = by
		}
		out = append(out, cp)
	}
	for _, h := range hits {
		add(h.plugin, "")
	}
	return out, warnings
}

// installCommands lists the Claude Code commands that install plugins in order.
// Each non-builtin marketplace is added once before the first install.
func (s *Survey) installCommands(plugins []Plugin) []string {
	cmds := []string{}
	added := map[string]bool{}
	for _, p := range plugins {
		if added[p.Marketplace] {
			continue
		}
		added[p.Marketplace] = true
		if m, ok := s.marketplace(p.Marketplace); ok && !m.Builtin {
			cmds = append(cmds, "/plugin marketplace add "+m.Source)
		}
	}
	for _, p := range plugins {
		cmds = append(cmds, "/plugin install "+p.ID+"@"+p.Marketplace)
	}
	return cmds
}

// catalogPlugins turns picked plugins back into catalog entries.
func (s *Survey) catalogPlugins(ids []string) []Plugin {
	list := make([]Plugin, 0, len(ids))
	for _, id := range ids {
		if p, ok := s.plugin(id); ok {
			list = append(list, p)
		}
	}
	return list
}

// ResolvePlugins reads saved plugin IDs through the current catalog without matching tags again.
// Plugins that left the catalog or lost their vetting are dropped with a warning.
// Tools other than Claude Code get no plugins.
func (s *Survey) ResolvePlugins(tool string, pluginIDs []string) PluginResolution {
	res := PluginResolution{Plugins: []ResolvedPlugin{}, InstallCommands: []string{}, Warnings: []string{}}
	if tool != ToolClaude {
		return res
	}
	var list []Plugin
	for _, id := range pluginIDs {
		p, ok := s.plugin(id)
		switch {
		case !ok:
			res.Warnings = append(res.Warnings, "현재 설문에 없는 plugin을 뺐습니다: "+id)
		case !p.Vetted:
			res.Warnings = append(res.Warnings, "검수가 끝나지 않은 plugin을 뺐습니다: "+id)
		default:
			list = append(list, p)
		}
	}
	// Why: requires added to the catalog after the kit was saved must still install first.
	ordered := s.withRequired(list)
	for _, p := range ordered {
		res.Plugins = append(res.Plugins, ResolvedPlugin{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description})
	}
	if len(ordered) > 0 {
		res.InstallCommands = s.installCommands(ordered)
	}
	return res
}

// withRequired puts the vetted plugins each entry requires before it, once each, keeping the saved order otherwise.
func (s *Survey) withRequired(list []Plugin) []Plugin {
	out := make([]Plugin, 0, len(list))
	seen := map[string]bool{}
	var add func(p Plugin)
	add = func(p Plugin) {
		if seen[p.ID] {
			return
		}
		seen[p.ID] = true
		for _, id := range p.Requires {
			if dep, ok := s.plugin(id); ok && dep.Vetted {
				add(dep)
			}
		}
		out = append(out, p)
	}
	for _, p := range list {
		add(p)
	}
	return out
}

func (c *checker) plugins() {
	markets := map[string]bool{}
	for i, m := range c.s.Marketplaces {
		if !pluginIDPattern.MatchString(m.ID) || !sourcePattern.MatchString(m.Source) || markets[m.ID] {
			c.fail("marketplaces[%d]: needs a unique id and a source like owner/repo", i)
		}
		markets[m.ID] = true
	}
	for _, q := range c.s.Questions {
		for _, o := range q.Options {
			c.optionTags(q.ID, o)
		}
	}
	ids := map[string]bool{}
	for _, p := range c.s.Plugins {
		ids[p.ID] = true
	}
	seen := map[string]bool{}
	for i, p := range c.s.Plugins {
		if !pluginIDPattern.MatchString(p.ID) || seen[p.ID] {
			c.fail("plugins[%d]: needs a unique id made of letters, digits, dot, dash, or underscore", i)
		}
		seen[p.ID] = true
		where := "plugin " + p.ID
		if !markets[p.Marketplace] {
			c.fail("%s: unknown marketplace %q", where, p.Marketplace)
		}
		if p.Title == "" || p.Description == "" {
			c.fail("%s: title and description are required", where)
		}
		if len(p.Tags) == 0 {
			c.fail("%s: tags are required", where)
		}
		tagSeen := map[string]bool{}
		for _, t := range p.Tags {
			if t == "" || tagSeen[t] {
				c.fail("%s: tag %q is empty or listed twice", where, t)
			}
			tagSeen[t] = true
		}
		if len(p.Core) == 0 {
			c.fail("%s: core is required", where)
		}
		for _, entry := range p.Core {
			for _, t := range strings.Split(entry, "+") {
				if !tagSeen[t] {
					c.fail("%s: core tag %q must also be in tags", where, t)
				}
			}
		}
		for _, id := range p.Requires {
			dep, ok := c.s.plugin(id)
			switch {
			case id == p.ID:
				c.fail("%s: requires itself", where)
			case !ids[id] || !ok:
				c.fail("%s: unknown required plugin %q", where, id)
			case p.Vetted && !dep.Vetted:
				c.fail("%s: requires the unvetted plugin %q", where, id)
			}
		}
	}
	c.pluginCycles()
}

func (c *checker) optionTags(question string, o Option) {
	seen := map[string]bool{}
	for _, t := range o.Tags {
		if t == "" || seen[t] {
			c.fail("question %q option %q: tag %q is empty or listed twice", question, o.ID, t)
		}
		seen[t] = true
	}
}

// pluginCycles rejects plugins that require each other, directly or through others.
func (c *checker) pluginCycles() {
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var visit func(id string) bool
	visit = func(id string) bool {
		switch state[id] {
		case visiting:
			return true
		case done:
			return false
		}
		state[id] = visiting
		if p, ok := c.s.plugin(id); ok {
			for _, dep := range p.Requires {
				if visit(dep) {
					return true
				}
			}
		}
		state[id] = done
		return false
	}
	for _, p := range c.s.Plugins {
		if visit(p.ID) {
			c.fail("plugin %q: required plugins form a cycle", p.ID)
			return
		}
	}
}
