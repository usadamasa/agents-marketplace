package main

import (
	"sort"
	"strings"
	"time"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/analyze-tokens/internal/transcript"
)

// component の種類。hook と LSP は transcript に呼び出しが残らないので数えられない。
const (
	kindSkill = "skill"
	kindSlash = "slash"
	kindAgent = "agent"
	kindMCP   = "mcp"
)

const dateLayout = "2006-01-02"

// mcpPluginPrefix は plugin が配る MCP server の名前の接頭辞 (plugin_<plugin>_<server>)。
const mcpPluginPrefix = "plugin_"

// componentReport は --components の出力。
type componentReport struct {
	Period               periodInfo       `json:"period"`
	Sessions             int              `json:"sessions"`
	Plugins              []pluginUsage    `json:"plugins"`
	Components           []componentUsage `json:"components"`
	DeduplicatedMessages int              `json:"deduplicated_messages"`
}

// componentUsage は skill・slash command・agent・MCP server 1 つの利用。
type componentUsage struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Plugin   string `json:"plugin,omitempty"`
	Uses     int    `json:"uses"`
	LastUsed string `json:"last_used"`
	// 同じ種類で、plugin の接頭辞を除いた名前での利用。plugin へ移す前の呼び出しはこちらに残る
	BareNameUses     int    `json:"bare_name_uses,omitempty"`
	BareNameLastUsed string `json:"bare_name_last_used,omitempty"`
}

// pluginUsage は plugin 1 つの利用を種類別に足したもの。
type pluginUsage struct {
	Plugin   string `json:"plugin"`
	Skill    int    `json:"skill"`
	Slash    int    `json:"slash"`
	Agent    int    `json:"agent"`
	MCP      int    `json:"mcp"`
	Uses     int    `json:"uses"`
	LastUsed string `json:"last_used"`
}

type componentKey struct{ kind, name string }

type tally struct {
	uses int
	last time.Time
}

func (t *tally) add(ts time.Time) {
	t.uses++
	if ts.After(t.last) {
		t.last = ts
	}
}

// componentCounter は期間内の呼び出しを種類と名前ごとに数える。
type componentCounter struct {
	cutoff   time.Time // ゼロ値なら期間で絞らない
	byKey    map[componentKey]*tally
	from, to time.Time
}

func (c *componentCounter) add(kind, name string, ts time.Time) {
	if name == "" || ts.Before(c.cutoff) {
		return
	}
	k := componentKey{kind, name}
	if c.byKey[k] == nil {
		c.byKey[k] = &tally{}
	}
	c.byKey[k].add(ts)
	if c.from.IsZero() || ts.Before(c.from) {
		c.from = ts
	}
	if ts.After(c.to) {
		c.to = ts
	}
}

func (c *componentCounter) addSession(s *transcript.Session) {
	for _, t := range s.Turns {
		for _, u := range t.ToolUses {
			switch {
			case u.Skill != "":
				c.add(kindSkill, u.Skill, t.TS)
			case u.SubagentType != "":
				c.add(kindAgent, u.SubagentType, t.TS)
			case strings.HasPrefix(u.Name, "mcp__"):
				c.add(kindMCP, mcpServer(u.Name), t.TS)
			}
		}
	}
	for _, cmd := range s.Commands {
		c.add(kindSlash, cmd.Name, cmd.TS)
	}
}

// mcpServer は tool 名 mcp__<server>__<tool> の server の部分。
func mcpServer(tool string) string {
	server, _, _ := strings.Cut(strings.TrimPrefix(tool, "mcp__"), "__")
	return server
}

// pluginOf は component の名前から plugin 名を引く。plugin 由来でなければ空。
// MCP server は plugin_<plugin>_<server> の最初の _ で切るので、名前に _ を含む plugin は途中で切れる。
func pluginOf(kind, name string) string {
	if kind == kindMCP {
		rest, ok := strings.CutPrefix(name, mcpPluginPrefix)
		if !ok {
			return ""
		}
		plugin, _, _ := strings.Cut(rest, "_")
		return plugin
	}
	plugin, _, ok := strings.Cut(name, ":")
	// worktree の skill は <path>:<skill> の形で残る。パスは plugin ではない
	if !ok || strings.Contains(plugin, "/") {
		return ""
	}
	return plugin
}

func buildComponentReport(loaded *transcript.Loaded, days int, now time.Time) componentReport {
	c := &componentCounter{byKey: map[componentKey]*tally{}}
	if days > 0 {
		c.cutoff = now.Add(-time.Duration(days) * 24 * time.Hour)
	}
	for _, s := range loaded.Sessions {
		c.addSession(s)
		for _, sub := range s.Subagents {
			c.addSession(sub)
		}
	}

	rep := componentReport{
		Period:               periodInfo{Days: days},
		Sessions:             len(loaded.Sessions),
		Plugins:              []pluginUsage{},
		Components:           []componentUsage{},
		DeduplicatedMessages: loaded.Deduplicated,
	}
	if !c.from.IsZero() {
		rep.Period.From, rep.Period.To = c.from.Format(dateLayout), c.to.Format(dateLayout)
	}

	plugins := map[string]*pluginUsage{}
	pluginLast := map[string]time.Time{}
	for k, t := range c.byKey {
		u := componentUsage{Kind: k.kind, Name: k.name, Plugin: pluginOf(k.kind, k.name), Uses: t.uses, LastUsed: t.last.Format(dateLayout)}
		if u.Plugin != "" {
			if _, bare, ok := strings.Cut(k.name, ":"); ok && k.kind != kindMCP {
				if b := c.byKey[componentKey{k.kind, bare}]; b != nil {
					u.BareNameUses, u.BareNameLastUsed = b.uses, b.last.Format(dateLayout)
				}
			}
			p := plugins[u.Plugin]
			if p == nil {
				p = &pluginUsage{Plugin: u.Plugin}
				plugins[u.Plugin] = p
			}
			switch k.kind {
			case kindSkill:
				p.Skill += t.uses
			case kindSlash:
				p.Slash += t.uses
			case kindAgent:
				p.Agent += t.uses
			case kindMCP:
				p.MCP += t.uses
			}
			p.Uses += t.uses
			if t.last.After(pluginLast[u.Plugin]) {
				pluginLast[u.Plugin] = t.last
			}
		}
		rep.Components = append(rep.Components, u)
	}
	for name, p := range plugins {
		p.LastUsed = pluginLast[name].Format(dateLayout)
		rep.Plugins = append(rep.Plugins, *p)
	}
	sort.Slice(rep.Components, func(i, j int) bool {
		a, b := rep.Components[i], rep.Components[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	sort.Slice(rep.Plugins, func(i, j int) bool { return rep.Plugins[i].Plugin < rep.Plugins[j].Plugin })
	return rep
}
