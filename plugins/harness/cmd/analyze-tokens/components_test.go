package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// toolLine は tool_use を 1 つ持つ assistant 1 行。input は JSON リテラル。
func toolLine(id, ts, name, input string) string {
	return `{"type":"assistant","timestamp":"` + ts + `","message":{"id":"` + id + `","model":"claude-opus-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"tool_use","id":"tu-` + id + `","name":"` + name + `","input":` + input + `}]}}`
}

func commandLine(uuid, ts, name string) string {
	return `{"type":"user","uuid":"` + uuid + `","timestamp":"` + ts + `","message":{"role":"user","content":"<command-name>/` + name + `</command-name>"}}`
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runComponents(t *testing.T, root string, days int, all bool) componentReport {
	t.Helper()
	var out bytes.Buffer
	err := run(&out, runOptions{
		ProjectsDir: root, Days: days, All: all, Top: 10, Components: true,
		Now: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	var r componentReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("stdout が JSON ではない: %v\n%s", err, out.String())
	}
	return r
}

func findComponent(r componentReport, kind, name string) *componentUsage {
	for i := range r.Components {
		if r.Components[i].Kind == kind && r.Components[i].Name == name {
			return &r.Components[i]
		}
	}
	return nil
}

func findPlugin(r componentReport, name string) *pluginUsage {
	for i := range r.Plugins {
		if r.Plugins[i].Plugin == name {
			return &r.Plugins[i]
		}
	}
	return nil
}

func TestComponentsCountsEveryKindAndRollsUpByPlugin(t *testing.T) {
	root := t.TempDir()
	writeLines(t, filepath.Join(root, "-home-me-proj", "s1.jsonl"),
		toolLine("m1", "2026-10-01T10:00:00.000Z", "mcp__plugin_chrome-devtools-mcp_chrome-devtools__click", `{}`),
		toolLine("m2", "2026-10-02T10:00:00.000Z", "mcp__plugin_chrome-devtools-mcp_chrome-devtools__navigate", `{}`),
		toolLine("m3", "2026-10-03T10:00:00.000Z", "Skill", `{"skill":"chrome-devtools-mcp:troubleshooting"}`),
		toolLine("m4", "2026-10-04T10:00:00.000Z", "Agent", `{"subagent_type":"plugin-dev:skill-reviewer"}`),
		toolLine("m5", "2026-10-04T11:00:00.000Z", "Task", `{"subagent_type":"Explore"}`),
		toolLine("m6", "2026-10-04T12:00:00.000Z", "Agent", `{"prompt":"種別なし"}`),
		toolLine("m7", "2026-10-04T13:00:00.000Z", "mcp__terminal__run", `{}`),
		toolLine("m8", "2026-10-04T14:00:00.000Z", "Read", `{"file_path":"/x"}`),
		commandLine("u1", "2026-10-05T10:00:00.000Z", "claude-md-management:claude-md-improver"),
		commandLine("u2", "2026-10-05T11:00:00.000Z", "clear"),
		toolLine("m9", "2026-10-05T12:00:00.000Z", "Read", `{"file_path":"/y"}`),
	)
	r := runComponents(t, root, 30, false)

	mcp := findComponent(r, "mcp", "plugin_chrome-devtools-mcp_chrome-devtools")
	if mcp == nil || mcp.Uses != 2 || mcp.LastUsed != "2026-10-02" || mcp.Plugin != "chrome-devtools-mcp" {
		t.Errorf("plugin の MCP server: %+v", mcp)
	}
	if c := findComponent(r, "mcp", "terminal"); c == nil || c.Uses != 1 || c.Plugin != "" {
		t.Errorf("plugin 由来でない MCP server は plugin が空: %+v", c)
	}
	if c := findComponent(r, "agent", "plugin-dev:skill-reviewer"); c == nil || c.Uses != 1 || c.Plugin != "plugin-dev" {
		t.Errorf("plugin の agent: %+v", c)
	}
	if c := findComponent(r, "agent", "Explore"); c == nil || c.Uses != 1 || c.Plugin != "" {
		t.Errorf("組み込みの agent (tool 名 Task): %+v", c)
	}
	if c := findComponent(r, "slash", "claude-md-management:claude-md-improver"); c == nil || c.Uses != 1 || c.Plugin != "claude-md-management" {
		t.Errorf("plugin の slash command: %+v", c)
	}
	if got := len(r.Components); got != 7 {
		t.Errorf("components = %d, want 7 (Read と種別の無い Agent は数えない): %+v", got, r.Components)
	}

	p := findPlugin(r, "chrome-devtools-mcp")
	if p == nil || p.MCP != 2 || p.Skill != 1 || p.Uses != 3 || p.LastUsed != "2026-10-03" {
		t.Errorf("plugin の集計は種類をまたいで足し、最後の日付を採る: %+v", p)
	}
	if p := findPlugin(r, "plugin-dev"); p == nil || p.Agent != 1 || p.Uses != 1 {
		t.Errorf("agent だけ使った plugin: %+v", p)
	}
	if p := findPlugin(r, "claude-md-management"); p == nil || p.Slash != 1 || p.Uses != 1 {
		t.Errorf("slash だけ使った plugin: %+v", p)
	}
	if len(r.Plugins) != 3 {
		t.Errorf("plugins = %d, want 3: %+v", len(r.Plugins), r.Plugins)
	}
}

func TestComponentsJoinsUsesUnderTheBareName(t *testing.T) {
	// plugin へ移す前は接頭辞なしの名前で呼ばれていた。同じ種類の接頭辞なしの名前の回数を添える。
	root := t.TempDir()
	writeLines(t, filepath.Join(root, "proj", "s1.jsonl"),
		toolLine("m1", "2026-09-20T10:00:00.000Z", "Skill", `{"skill":"systematic-debugging"}`),
		toolLine("m2", "2026-09-21T10:00:00.000Z", "Skill", `{"skill":"systematic-debugging"}`),
		toolLine("m3", "2026-10-01T10:00:00.000Z", "Skill", `{"skill":"dev-workflow:systematic-debugging"}`),
		toolLine("m4", "2026-10-01T11:00:00.000Z", "Skill", `{"skill":".claude/worktrees/x:lint"}`),
	)
	r := runComponents(t, root, 0, true)
	c := findComponent(r, "skill", "dev-workflow:systematic-debugging")
	if c == nil || c.Uses != 1 || c.BareNameUses != 2 || c.BareNameLastUsed != "2026-09-21" {
		t.Errorf("接頭辞なしの名前の回数が添えられていない: %+v", c)
	}
	if c := findComponent(r, "skill", ".claude/worktrees/x:lint"); c == nil || c.Plugin != "" {
		t.Errorf("パスを接頭辞に持つ名前は plugin の skill ではない: %+v", c)
	}
	if len(r.Plugins) != 1 {
		t.Errorf("plugins = %+v, want dev-workflow だけ", r.Plugins)
	}
}

func TestComponentsCountsSubagentTranscriptsAndDropsEventsBeforeThePeriod(t *testing.T) {
	root := t.TempDir()
	writeLines(t, filepath.Join(root, "proj", "s1.jsonl"),
		// 期間 (10 日) より前の呼び出しは、同じセッションにあっても数えない
		toolLine("m1", "2026-09-01T10:00:00.000Z", "Skill", `{"skill":"old:skill"}`),
		commandLine("u1", "2026-09-01T10:00:00.000Z", "old:command"),
		toolLine("m2", "2026-10-05T10:00:00.000Z", "Skill", `{"skill":"new:skill"}`),
	)
	writeLines(t, filepath.Join(root, "proj", "s1", "subagents", "agent-a1.jsonl"),
		`{"type":"assistant","isSidechain":true,"timestamp":"2026-10-05T10:01:00.000Z","message":{"id":"a1","model":"claude-opus-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"tool_use","id":"tu1","name":"mcp__plugin_context7_context7__query","input":{}}]}}`,
	)
	r := runComponents(t, root, 10, false)
	if findComponent(r, "skill", "old:skill") != nil || findComponent(r, "slash", "old:command") != nil {
		t.Errorf("期間より前の呼び出しを数えている: %+v", r.Components)
	}
	if findComponent(r, "skill", "new:skill") == nil {
		t.Errorf("期間内の呼び出しが無い: %+v", r.Components)
	}
	if c := findComponent(r, "mcp", "plugin_context7_context7"); c == nil || c.Uses != 1 {
		t.Errorf("subagent の transcript の呼び出しが数えられていない: %+v", r.Components)
	}
	if r.Period.From != "2026-10-05" || r.Period.To != "2026-10-05" || r.Period.Days != 10 {
		t.Errorf("period = %+v", r.Period)
	}
}
